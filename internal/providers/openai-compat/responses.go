package openaicompat

import (
	"context"
	"io"
	"sort"
	"strings"

	"github.com/openai/openai-go/v3/packages/param"
	"github.com/openai/openai-go/v3/packages/ssestream"
	"github.com/openai/openai-go/v3/responses"
	"github.com/openai/openai-go/v3/shared"

	"github.com/bluespada/ox/internal/schema/events"
	"github.com/bluespada/ox/internal/schema/transport"
)

type responsesCall struct {
	id         string
	fallbackID string
	name       string
	args       strings.Builder
}

type responsesStream struct {
	ctx       context.Context
	stream    *ssestream.Stream[responses.ResponseStreamEventUnion]
	msg       transport.AssistantMessage
	texts     map[int]*strings.Builder
	reasoning map[int]*strings.Builder
	calls     map[int]*responsesCall
	pending   []transport.Event
	done      bool
}

func (c *Client) StreamResponses(ctx context.Context, req *transport.Request) (transport.Stream, error) {
	if err := c.validate(); err != nil {
		return nil, err
	}
	params, err := buildResponsesParams(req)
	if err != nil {
		return nil, err
	}
	stream := c.sdk.Responses.NewStreaming(ctx, params)
	if err := mapOpenAIError(stream.Err()); err != nil {
		_ = stream.Close()
		return nil, err
	}
	return &responsesStream{
		ctx:       ctx,
		stream:    stream,
		msg:       transport.AssistantMessage{Model: req.Model.ID},
		texts:     map[int]*strings.Builder{},
		reasoning: map[int]*strings.Builder{},
		calls:     map[int]*responsesCall{},
	}, nil
}

func buildResponsesParams(req *transport.Request) (responses.ResponseNewParams, error) {
	enabled, err := reasoningEnabled(req.Effort)
	if err != nil {
		return responses.ResponseNewParams{}, err
	}
	params := responses.ResponseNewParams{
		Model: req.Model.ID,
		Input: responses.ResponseNewParamsInputUnion{OfInputItemList: responsesInput(req)},
		Store: param.NewOpt(false),
	}
	if req.System != "" {
		params.Instructions = param.NewOpt(req.System)
	}
	if req.Model.MaxOutput > 0 {
		params.MaxOutputTokens = param.NewOpt(int64(req.Model.MaxOutput))
	}
	if req.Temperature != nil {
		params.Temperature = param.NewOpt(*req.Temperature)
	}
	if len(req.Tools) > 0 {
		params.Tools = responsesTools(req.Tools)
	}
	if req.Model.Reasoning && enabled {
		params.Reasoning = shared.ReasoningParam{
			Effort:  shared.ReasoningEffort(req.Effort),
			Summary: shared.ReasoningSummaryAuto,
		}
	}
	return params, nil
}

// responsesUserMessage builds one user input item, using a content list when
// the message carries images and a plain string otherwise.
func responsesUserMessage(msg *transport.Message) (responses.ResponseInputItemUnionParam, bool) {
	urls := userImageURLs(msg)
	if len(urls) == 0 {
		if msg.Text == "" {
			return responses.ResponseInputItemUnionParam{}, false
		}
		return responses.ResponseInputItemParamOfMessage(msg.Text, responses.EasyInputMessageRoleUser), true
	}
	content := make(responses.ResponseInputMessageContentListParam, 0, len(urls)+1)
	if msg.Text != "" {
		content = append(content, responses.ResponseInputContentParamOfInputText(msg.Text))
	}
	for _, url := range urls {
		image := responses.ResponseInputContentParamOfInputImage(responses.ResponseInputImageDetailAuto)
		image.OfInputImage.ImageURL = param.NewOpt(url)
		content = append(content, image)
	}
	return responses.ResponseInputItemParamOfMessage(content, responses.EasyInputMessageRoleUser), true
}

func responsesInput(req *transport.Request) []responses.ResponseInputItemUnionParam {
	items := make([]responses.ResponseInputItemUnionParam, 0, len(req.Messages))
	for i := range req.Messages {
		msg := &req.Messages[i]
		switch msg.Role {
		case transport.RoleUser:
			if item, ok := responsesUserMessage(msg); ok {
				items = append(items, item)
			}
		case transport.RoleAssistant:
			if msg.Text != "" {
				items = append(items, responses.ResponseInputItemParamOfMessage(msg.Text, responses.EasyInputMessageRoleAssistant))
			}
			for _, call := range msg.ToolCalls {
				items = append(items, responses.ResponseInputItemParamOfFunctionCall(
					string(rawObject(call.Arguments)),
					call.ID,
					call.Name,
				))
			}
		case transport.RoleTool:
			output := msg.Text
			if output == "" {
				output = noToolOutput
			}
			item := responses.ResponseInputItemParamOfFunctionCallOutput(output)
			item.OfFunctionCallOutput.CallID = param.NewOpt(msg.ToolCallID)
			items = append(items, item)
		}
	}
	return items
}

func responsesTools(tools []transport.Tool) []responses.ToolUnionParam {
	out := make([]responses.ToolUnionParam, 0, len(tools))
	for _, tool := range tools {
		item := responses.ToolParamOfFunction(tool.Name, parametersMap(tool.Parameters), false)
		if tool.Description != "" {
			item.OfFunction.Description = param.NewOpt(tool.Description)
		}
		out = append(out, item)
	}
	return out
}

func (s *responsesStream) Next() (transport.Event, error) {
	for {
		if len(s.pending) > 0 {
			ev := s.pending[0]
			s.pending = s.pending[1:]
			return ev, nil
		}
		if s.done {
			return transport.Event{}, io.EOF
		}
		if !s.stream.Next() {
			if s.ctx.Err() != nil {
				return transport.Event{}, s.ctx.Err()
			}
			if err := s.stream.Err(); err != nil {
				return transport.Event{}, mapOpenAIError(err)
			}
			return transport.Event{}, transport.ErrStreamIncomplete
		}
		current := s.stream.Current()
		s.handle(&current)
	}
}

func (s *responsesStream) Close() error {
	s.done = true
	return s.stream.Close()
}

func (s *responsesStream) handle(event *responses.ResponseStreamEventUnion) {
	switch event.Type {
	case "response.output_item.added":
		s.handleItemAdded(int(event.OutputIndex), &event.Item)
	case "response.output_text.delta", "response.refusal.delta":
		s.appendText(int(event.OutputIndex), event.Delta)
	case "response.reasoning_summary_text.delta", "response.reasoning_text.delta":
		s.appendReasoning(int(event.OutputIndex), event.Delta)
	case "response.function_call_arguments.delta":
		if call, ok := s.calls[int(event.OutputIndex)]; ok {
			call.args.WriteString(event.Delta)
		}
	case "response.function_call_arguments.done":
		if call, ok := s.calls[int(event.OutputIndex)]; ok {
			call.args.Reset()
			call.args.WriteString(event.Arguments)
		}
	case "response.output_item.done":
		s.handleItemDone(int(event.OutputIndex), &event.Item)
	case "response.completed", "response.incomplete":
		s.handleTerminal(&event.Response)
	case "response.failed":
		s.handleFailed(&event.Response)
	case "error":
		s.emitError(errorMessage(event.Code, event.Message))
	}
}

func (s *responsesStream) handleItemAdded(index int, item *responses.ResponseOutputItemUnion) {
	if item.Type != "function_call" {
		return
	}
	call := item.AsFunctionCall()
	state := &responsesCall{id: call.CallID, fallbackID: call.ID, name: call.Name}
	if call.Arguments != "" {
		state.args.WriteString(call.Arguments)
	}
	s.calls[index] = state
}

func (s *responsesStream) handleItemDone(index int, item *responses.ResponseOutputItemUnion) {
	switch item.Type {
	case "message":
		text, ok := messageText(item.AsMessage().Content)
		if ok {
			b := s.part(s.texts, index)
			b.Reset()
			b.WriteString(text)
		}
	case "reasoning":
		reasoning := item.AsReasoning()
		reasoningText := joinSummary(reasoning.Summary)
		if reasoningText == "" {
			reasoningText = joinReasoningContent(reasoning.Content)
		}
		if reasoningText != "" {
			b := s.part(s.reasoning, index)
			b.Reset()
			b.WriteString(reasoningText)
		}
	case "function_call":
		call := item.AsFunctionCall()
		s.finishCall(index, call.CallID, call.ID, call.Name, call.Arguments)
	}
}

func (s *responsesStream) appendText(index int, delta string) {
	if delta == "" {
		return
	}
	s.part(s.texts, index).WriteString(delta)
	s.pending = append(s.pending, transport.Event{Type: events.EventTextDelta, Delta: delta})
}

func (s *responsesStream) appendReasoning(index int, delta string) {
	if delta == "" {
		return
	}
	s.part(s.reasoning, index).WriteString(delta)
	s.pending = append(s.pending, transport.Event{Type: events.EventReasoningDelta, Delta: delta})
}

func (s *responsesStream) part(parts map[int]*strings.Builder, index int) *strings.Builder {
	b := parts[index]
	if b == nil {
		b = &strings.Builder{}
		parts[index] = b
	}
	return b
}

func (s *responsesStream) finishCall(index int, callID, fallbackID, name, arguments string) {
	call, ok := s.calls[index]
	if !ok {
		call = &responsesCall{}
		s.calls[index] = call
	}
	if callID != "" {
		call.id = callID
	}
	if fallbackID != "" {
		call.fallbackID = fallbackID
	}
	if name != "" {
		call.name = name
	}
	if arguments != "" {
		call.args.Reset()
		call.args.WriteString(arguments)
	}
	delete(s.calls, index)
	s.finishCallState(call)
}

func (s *responsesStream) finishCallState(call *responsesCall) {
	id := call.id
	if id == "" {
		id = call.fallbackID
	}
	args, argsErr := toolArguments([]byte(call.args.String()))
	tc := transport.ToolCall{ID: id, Name: call.name, Arguments: args, ArgumentsError: argsErr}
	s.msg.ToolCalls = append(s.msg.ToolCalls, tc)
	ev := tc
	s.pending = append(s.pending, transport.Event{Type: events.EventToolCall, ToolCall: &ev})
}

func (s *responsesStream) finishPendingCalls() {
	indexes := make([]int, 0, len(s.calls))
	for index := range s.calls {
		indexes = append(indexes, index)
	}
	sort.Ints(indexes)
	for _, index := range indexes {
		call := s.calls[index]
		delete(s.calls, index)
		s.finishCallState(call)
	}
}

func (s *responsesStream) handleTerminal(response *responses.Response) {
	if response.ID != "" {
		s.msg.ID = response.ID
	}
	if model := response.Model; model != "" {
		s.msg.Model = model
	}
	s.applyUsage(&response.Usage)
	s.finishPendingCalls()
	stop, errMsg := mapResponsesStatus(string(response.Status), response.IncompleteDetails.Reason)
	s.msg.StopReason = stop
	if stop == transport.StopReasonStop && len(s.msg.ToolCalls) > 0 {
		s.msg.StopReason = transport.StopReasonToolUse
	}
	if errMsg != "" {
		s.emitError(errMsg)
		return
	}
	s.emitDone()
}

func (s *responsesStream) handleFailed(response *responses.Response) {
	if response.ID != "" {
		s.msg.ID = response.ID
	}
	if model := response.Model; model != "" {
		s.msg.Model = model
	}
	s.applyUsage(&response.Usage)
	s.finishPendingCalls()
	message := "response failed"
	switch {
	case response.Error.Message != "" || response.Error.Code != "":
		message = errorMessage(string(response.Error.Code), response.Error.Message)
	case response.IncompleteDetails.Reason != "":
		message = "incomplete: " + response.IncompleteDetails.Reason
	}
	s.emitError(message)
}

func (s *responsesStream) applyUsage(usage *responses.ResponseUsage) {
	cached := int(usage.InputTokensDetails.CachedTokens)
	write := int(usage.InputTokensDetails.CacheWriteTokens)
	input := max(0, int(usage.InputTokens)-cached-write)
	output := int(usage.OutputTokens)
	var reasoning *int
	if usage.OutputTokensDetails.JSON.ReasoningTokens.Valid() {
		n := int(usage.OutputTokensDetails.ReasoningTokens)
		reasoning = &n
	}
	total := int(usage.TotalTokens)
	if total == 0 {
		total = input + output + cached + write
	}
	s.msg.Usage = transport.Usage{
		Input:       input,
		Output:      output,
		CacheRead:   cached,
		CacheWrite:  write,
		Reasoning:   reasoning,
		TotalTokens: total,
	}
}

func (s *responsesStream) emitDone() {
	s.finalizeMessage()
	msg := s.msg
	s.pending = append(s.pending, transport.Event{Type: events.EventDone, Message: &msg})
	s.done = true
}

func (s *responsesStream) emitError(message string) {
	s.finalizeMessage()
	s.msg.StopReason = transport.StopReasonError
	s.msg.Error = message
	msg := s.msg
	s.pending = append(s.pending, transport.Event{Type: events.EventError, Error: message, Message: &msg})
	s.done = true
}

func (s *responsesStream) finalizeMessage() {
	s.msg.Text = joinBuilders(s.texts)
	s.msg.Reasoning = joinBuilders(s.reasoning)
}

func joinBuilders(parts map[int]*strings.Builder) string {
	if len(parts) == 0 {
		return ""
	}
	indexes := make([]int, 0, len(parts))
	for index := range parts {
		indexes = append(indexes, index)
	}
	sort.Ints(indexes)
	var b strings.Builder
	for _, index := range indexes {
		b.WriteString(parts[index].String())
	}
	return b.String()
}

func messageText(content []responses.ResponseOutputMessageContentUnion) (string, bool) {
	if len(content) == 0 {
		return "", false
	}
	var b strings.Builder
	for i := range content {
		part := &content[i]
		if part.Type == "output_text" {
			b.WriteString(part.Text)
		} else {
			b.WriteString(part.Refusal)
		}
	}
	return b.String(), true
}

func joinSummary(parts []responses.ResponseReasoningItemSummary) string {
	var b strings.Builder
	for index, part := range parts {
		if index > 0 {
			b.WriteString("\n\n")
		}
		b.WriteString(part.Text)
	}
	return b.String()
}

func joinReasoningContent(parts []responses.ResponseReasoningItemContent) string {
	var b strings.Builder
	for index, part := range parts {
		if index > 0 {
			b.WriteString("\n\n")
		}
		b.WriteString(part.Text)
	}
	return b.String()
}

func mapResponsesStatus(status, incompleteReason string) (stop transport.StopReason, message string) {
	if status == "incomplete" {
		if incompleteReason == "max_output_tokens" {
			return transport.StopReasonLength, ""
		}
		if incompleteReason != "" {
			return transport.StopReasonError, "response incomplete: " + incompleteReason
		}
		return transport.StopReasonError, "response incomplete"
	}
	if status == "failed" || status == "cancelled" {
		return transport.StopReasonError, "response " + status
	}
	return transport.StopReasonStop, ""
}
