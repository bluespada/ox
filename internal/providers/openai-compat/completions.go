package openaicompat

import (
	"context"
	"encoding/json"
	"io"
	"sort"
	"strings"

	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/packages/param"
	"github.com/openai/openai-go/v3/packages/respjson"
	"github.com/openai/openai-go/v3/packages/ssestream"
	"github.com/openai/openai-go/v3/shared"

	"github.com/bluespada/ox/internal/schema/events"
	"github.com/bluespada/ox/internal/schema/transport"
)

type completionsCall struct {
	id   string
	name string
	args strings.Builder
}

type completionsStream struct {
	ctx       context.Context
	stream    *ssestream.Stream[openai.ChatCompletionChunk]
	msg       transport.AssistantMessage
	text      strings.Builder
	reasoning strings.Builder
	calls     map[int64]*completionsCall
	pending   []transport.Event
	done      bool
	sawFinish bool
}

func (c *Client) StreamCompletions(ctx context.Context, req *transport.Request) (transport.Stream, error) {
	if err := c.validate(); err != nil {
		return nil, err
	}
	params, err := buildCompletionsParams(req)
	if err != nil {
		return nil, err
	}
	stream := c.sdk.Chat.Completions.NewStreaming(ctx, params).WithEventsMode()
	if err := mapOpenAIError(stream.Err()); err != nil {
		_ = stream.Close()
		return nil, err
	}
	return &completionsStream{
		ctx:    ctx,
		stream: stream,
		msg:    transport.AssistantMessage{Model: req.Model.ID},
		calls:  map[int64]*completionsCall{},
	}, nil
}

func buildCompletionsParams(req *transport.Request) (openai.ChatCompletionNewParams, error) {
	enabled, err := reasoningEnabled(req.Effort)
	if err != nil {
		return openai.ChatCompletionNewParams{}, err
	}
	params := openai.ChatCompletionNewParams{
		Model:         req.Model.ID,
		Messages:      completionsMessages(req),
		StreamOptions: openai.ChatCompletionStreamOptionsParam{IncludeUsage: param.NewOpt(true)},
	}
	if req.Model.MaxOutput > 0 {
		params.MaxCompletionTokens = param.NewOpt(int64(req.Model.MaxOutput))
	}
	if req.Temperature != nil {
		params.Temperature = param.NewOpt(*req.Temperature)
	}
	if len(req.Tools) > 0 {
		params.Tools = completionsTools(req.Tools)
	}
	if req.Model.Reasoning && enabled {
		params.ReasoningEffort = shared.ReasoningEffort(req.Effort)
	}
	return params, nil
}

// completionsUserMessage builds one user message, using content parts when the
// message carries images and a plain string otherwise.
func completionsUserMessage(msg *transport.Message) (openai.ChatCompletionMessageParamUnion, bool) {
	urls := userImageURLs(msg)
	if len(urls) == 0 {
		if msg.Text == "" {
			return openai.ChatCompletionMessageParamUnion{}, false
		}
		return openai.UserMessage(msg.Text), true
	}
	parts := make([]openai.ChatCompletionContentPartUnionParam, 0, len(urls)+1)
	if msg.Text != "" {
		parts = append(parts, openai.TextContentPart(msg.Text))
	}
	for _, url := range urls {
		parts = append(parts, openai.ImageContentPart(openai.ChatCompletionContentPartImageImageURLParam{URL: url}))
	}
	return openai.UserMessage(parts), true
}

func completionsMessages(req *transport.Request) []openai.ChatCompletionMessageParamUnion {
	msgs := make([]openai.ChatCompletionMessageParamUnion, 0, len(req.Messages)+1)
	if req.System != "" {
		msgs = append(msgs, openai.SystemMessage(req.System))
	}
	for i := range req.Messages {
		msg := &req.Messages[i]
		switch msg.Role {
		case transport.RoleUser:
			if m, ok := completionsUserMessage(msg); ok {
				msgs = append(msgs, m)
			}
		case transport.RoleAssistant:
			calls := make([]openai.ChatCompletionMessageToolCallUnionParam, 0, len(msg.ToolCalls))
			for _, call := range msg.ToolCalls {
				calls = append(calls, openai.ChatCompletionMessageToolCallUnionParam{
					OfFunction: &openai.ChatCompletionMessageFunctionToolCallParam{
						ID: call.ID,
						Function: openai.ChatCompletionMessageFunctionToolCallFunctionParam{
							Arguments: string(rawObject(call.Arguments)),
							Name:      call.Name,
						},
					},
				})
			}
			if msg.Text == "" && len(calls) == 0 {
				continue
			}
			assistant := openai.ChatCompletionAssistantMessageParam{ToolCalls: calls}
			if msg.Text != "" {
				assistant.Content = openai.ChatCompletionAssistantMessageParamContentUnion{
					OfString: param.NewOpt(msg.Text),
				}
			}
			msgs = append(msgs, openai.ChatCompletionMessageParamUnion{OfAssistant: &assistant})
		case transport.RoleTool:
			content := msg.Text
			if content == "" {
				content = noToolOutput
			}
			msgs = append(msgs, openai.ToolMessage(content, msg.ToolCallID))
		}
	}
	return msgs
}

func completionsTools(tools []transport.Tool) []openai.ChatCompletionToolUnionParam {
	out := make([]openai.ChatCompletionToolUnionParam, 0, len(tools))
	for _, tool := range tools {
		function := shared.FunctionDefinitionParam{
			Name:       tool.Name,
			Parameters: shared.FunctionParameters(parametersMap(tool.Parameters)),
		}
		if tool.Description != "" {
			function.Description = param.NewOpt(tool.Description)
		}
		out = append(out, openai.ChatCompletionFunctionTool(function))
	}
	return out
}

func (s *completionsStream) Next() (transport.Event, error) {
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
			if s.sawFinish {
				s.finalize()
				continue
			}
			return transport.Event{}, transport.ErrStreamIncomplete
		}
		current := s.stream.Current()
		s.handle(&current)
	}
}

func (s *completionsStream) Close() error {
	s.done = true
	return s.stream.Close()
}

func (s *completionsStream) handle(chunk *openai.ChatCompletionChunk) {
	if field, ok := chunk.JSON.ExtraFields["error"]; ok {
		message := providerErrorMessage(field.Raw())
		s.msg.StopReason = transport.StopReasonError
		s.msg.Error = message
		msg := s.snapshot()
		s.pending = append(s.pending, transport.Event{Type: events.EventError, Error: message, Message: &msg})
		s.done = true
		return
	}
	if chunk.ID != "" && s.msg.ID == "" {
		s.msg.ID = chunk.ID
	}
	if chunk.Model != "" {
		s.msg.Model = chunk.Model
	}
	if chunk.JSON.Usage.Valid() {
		s.applyUsage(&chunk.Usage)
	}
	for i := range chunk.Choices {
		choice := &chunk.Choices[i]
		s.applyDelta(&choice.Delta)
		if choice.FinishReason != "" {
			s.sawFinish = true
			s.msg.StopReason = mapCompletionsFinishReason(choice.FinishReason)
			if s.msg.StopReason == transport.StopReasonError {
				s.msg.Error = "Provider finish_reason: " + choice.FinishReason
			}
		}
	}
}

func (s *completionsStream) applyDelta(delta *openai.ChatCompletionChunkChoiceDelta) {
	if reasoning := extraReasoning(delta); reasoning != "" {
		s.reasoning.WriteString(reasoning)
		s.pending = append(s.pending, transport.Event{Type: events.EventReasoningDelta, Delta: reasoning})
	}
	if delta.Content != "" {
		s.text.WriteString(delta.Content)
		s.pending = append(s.pending, transport.Event{Type: events.EventTextDelta, Delta: delta.Content})
	}
	for i := range delta.ToolCalls {
		deltaCall := &delta.ToolCalls[i]
		call := s.calls[deltaCall.Index]
		if call == nil {
			call = &completionsCall{}
			s.calls[deltaCall.Index] = call
		}
		if deltaCall.ID != "" {
			call.id = deltaCall.ID
		}
		if deltaCall.Function.Name != "" {
			call.name = deltaCall.Function.Name
		}
		call.args.WriteString(deltaCall.Function.Arguments)
	}
}

func extraReasoning(delta *openai.ChatCompletionChunkChoiceDelta) string {
	for _, key := range []string{"reasoning_content", "reasoning"} {
		field, ok := delta.JSON.ExtraFields[key]
		if !ok {
			continue
		}
		var text string
		if err := json.Unmarshal([]byte(field.Raw()), &text); err == nil && text != "" {
			return text
		}
	}
	return ""
}

func providerErrorMessage(raw string) string {
	var payload struct {
		Message string `json:"message"`
		Type    string `json:"type"`
	}
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		return "unknown provider error"
	}
	switch {
	case payload.Message != "":
		return payload.Message
	case payload.Type != "":
		return payload.Type
	default:
		return "unknown provider error"
	}
}

func (s *completionsStream) applyUsage(usage *openai.CompletionUsage) {
	cached := int(usage.PromptTokensDetails.CachedTokens)
	if !usage.PromptTokensDetails.JSON.CachedTokens.Valid() {
		if n, ok := usageExtraInt(usage.JSON.ExtraFields, "prompt_cache_hit_tokens", "cached_tokens"); ok {
			cached = n
		}
	}
	write := int(usage.PromptTokensDetails.CacheWriteTokens)
	input := max(0, int(usage.PromptTokens)-cached-write)
	output := int(usage.CompletionTokens)
	s.msg.Usage = transport.Usage{
		Input:       input,
		Output:      output,
		CacheRead:   cached,
		CacheWrite:  write,
		Reasoning:   reasoningTokens(usage),
		TotalTokens: input + output + cached + write,
	}
}

func reasoningTokens(usage *openai.CompletionUsage) *int {
	if usage.CompletionTokensDetails.ReasoningTokens != 0 {
		n := int(usage.CompletionTokensDetails.ReasoningTokens)
		return &n
	}
	if n, ok := usageExtraInt(usage.JSON.ExtraFields, "reasoning_tokens"); ok {
		return &n
	}
	if usage.CompletionTokensDetails.JSON.ReasoningTokens.Valid() {
		zero := 0
		return &zero
	}
	return nil
}

func usageExtraInt(fields map[string]respjson.Field, keys ...string) (int, bool) {
	for _, key := range keys {
		field, ok := fields[key]
		if !ok {
			continue
		}
		raw := field.Raw()
		if raw == "" || raw == "null" {
			continue
		}
		var n int64
		if err := json.Unmarshal([]byte(raw), &n); err == nil {
			return int(n), true
		}
	}
	return 0, false
}

func (s *completionsStream) finalize() {
	indexes := make([]int64, 0, len(s.calls))
	for index := range s.calls {
		indexes = append(indexes, index)
	}
	sort.Slice(indexes, func(i, j int) bool { return indexes[i] < indexes[j] })
	for _, index := range indexes {
		call := s.calls[index]
		delete(s.calls, index)
		args, argsErr := toolArguments([]byte(call.args.String()))
		tc := transport.ToolCall{ID: call.id, Name: call.name, Arguments: args, ArgumentsError: argsErr}
		s.msg.ToolCalls = append(s.msg.ToolCalls, tc)
		ev := tc
		s.pending = append(s.pending, transport.Event{Type: events.EventToolCall, ToolCall: &ev})
	}
	if s.msg.StopReason == "" {
		if len(s.msg.ToolCalls) > 0 {
			s.msg.StopReason = transport.StopReasonToolUse
		} else {
			s.msg.StopReason = transport.StopReasonStop
		}
	}
	msg := s.snapshot()
	if msg.StopReason == transport.StopReasonError {
		s.pending = append(s.pending, transport.Event{Type: events.EventError, Error: msg.Error, Message: &msg})
	} else {
		s.pending = append(s.pending, transport.Event{Type: events.EventDone, Message: &msg})
	}
	s.done = true
}

func (s *completionsStream) snapshot() transport.AssistantMessage {
	s.msg.Text = s.text.String()
	s.msg.Reasoning = s.reasoning.String()
	return s.msg
}

func mapCompletionsFinishReason(reason string) transport.StopReason {
	switch reason {
	case "stop", "end":
		return transport.StopReasonStop
	case "length":
		return transport.StopReasonLength
	case "function_call", "tool_calls":
		return transport.StopReasonToolUse
	default:
		return transport.StopReasonError
	}
}
