package openaicompat

import (
	"context"
	"encoding/json"
	"io"
	"sort"
	"strings"

	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/packages/param"
	"github.com/openai/openai-go/v3/packages/ssestream"
	"github.com/openai/openai-go/v3/shared"

	"github.com/bluespada/ox/internal/providers"
)

type completionsCall struct {
	id   string
	name string
	args strings.Builder
}

type completionsStream struct {
	ctx       context.Context
	stream    *ssestream.Stream[openai.ChatCompletionChunk]
	msg       providers.AssistantMessage
	text      strings.Builder
	thinking  strings.Builder
	calls     map[int64]*completionsCall
	pending   []providers.Event
	done      bool
	sawFinish bool
}

func (c *Client) StreamCompletions(ctx context.Context, req *providers.Request) (providers.Stream, error) {
	if err := c.validate(); err != nil {
		return nil, err
	}
	stream := c.sdk.Chat.Completions.NewStreaming(ctx, buildCompletionsParams(req)).WithEventsMode()
	if err := mapOpenAIError(stream.Err()); err != nil {
		_ = stream.Close()
		return nil, err
	}
	return &completionsStream{
		ctx:    ctx,
		stream: stream,
		msg:    providers.AssistantMessage{Model: req.Model.ID},
		calls:  map[int64]*completionsCall{},
	}, nil
}

func buildCompletionsParams(req *providers.Request) openai.ChatCompletionNewParams {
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
	if req.Model.Reasoning && reasoningEnabled(req.Effort) {
		params.ReasoningEffort = shared.ReasoningEffort(req.Effort)
	}
	return params
}

func completionsMessages(req *providers.Request) []openai.ChatCompletionMessageParamUnion {
	msgs := make([]openai.ChatCompletionMessageParamUnion, 0, len(req.Messages)+1)
	if req.System != "" {
		msgs = append(msgs, openai.SystemMessage(req.System))
	}
	for i := range req.Messages {
		msg := &req.Messages[i]
		switch msg.Role {
		case providers.RoleUser:
			if msg.Text == "" {
				continue
			}
			msgs = append(msgs, openai.UserMessage(msg.Text))
		case providers.RoleAssistant:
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
		case providers.RoleTool:
			content := msg.Text
			if content == "" {
				content = noToolOutput
			}
			msgs = append(msgs, openai.ToolMessage(content, msg.ToolCallID))
		}
	}
	return msgs
}

func completionsTools(tools []providers.Tool) []openai.ChatCompletionToolUnionParam {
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

func (s *completionsStream) Next() (providers.Event, error) {
	for {
		if len(s.pending) > 0 {
			ev := s.pending[0]
			s.pending = s.pending[1:]
			return ev, nil
		}
		if s.done {
			return providers.Event{}, io.EOF
		}
		if !s.stream.Next() {
			if s.ctx.Err() != nil {
				return providers.Event{}, s.ctx.Err()
			}
			if err := s.stream.Err(); err != nil {
				return providers.Event{}, mapOpenAIError(err)
			}
			if s.sawFinish {
				s.finalize()
				continue
			}
			return providers.Event{}, providers.ErrStreamIncomplete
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
		s.msg.StopReason = providers.StopReasonError
		s.msg.Error = message
		msg := s.snapshot()
		s.pending = append(s.pending, providers.Event{Type: providers.EventError, Error: message, Message: &msg})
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
			if s.msg.StopReason == providers.StopReasonError {
				s.msg.Error = "Provider finish_reason: " + choice.FinishReason
			}
		}
	}
}

func (s *completionsStream) applyDelta(delta *openai.ChatCompletionChunkChoiceDelta) {
	if thinking := extraReasoning(delta); thinking != "" {
		s.thinking.WriteString(thinking)
		s.pending = append(s.pending, providers.Event{Type: providers.EventThinkingDelta, Delta: thinking})
	}
	if delta.Content != "" {
		s.text.WriteString(delta.Content)
		s.pending = append(s.pending, providers.Event{Type: providers.EventTextDelta, Delta: delta.Content})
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
	cached := usage.PromptTokensDetails.CachedTokens
	write := usage.PromptTokensDetails.CacheWriteTokens
	input := int(usage.PromptTokens - cached - write)
	if input < 0 {
		input = 0
	}
	s.msg.Usage = providers.Usage{
		Input:      input,
		Output:     int(usage.CompletionTokens),
		CacheRead:  int(cached),
		CacheWrite: int(write),
		Total:      input + int(usage.CompletionTokens) + int(cached) + int(write),
	}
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
		tc := providers.ToolCall{ID: call.id, Name: call.name, Arguments: args, ArgumentsError: argsErr}
		s.msg.ToolCalls = append(s.msg.ToolCalls, tc)
		ev := tc
		s.pending = append(s.pending, providers.Event{Type: providers.EventToolCall, ToolCall: &ev})
	}
	if s.msg.StopReason == "" {
		if len(s.msg.ToolCalls) > 0 {
			s.msg.StopReason = providers.StopReasonToolUse
		} else {
			s.msg.StopReason = providers.StopReasonStop
		}
	}
	msg := s.snapshot()
	if msg.StopReason == providers.StopReasonError {
		s.pending = append(s.pending, providers.Event{Type: providers.EventError, Error: msg.Error, Message: &msg})
	} else {
		s.pending = append(s.pending, providers.Event{Type: providers.EventDone, Message: &msg})
	}
	s.done = true
}

func (s *completionsStream) snapshot() providers.AssistantMessage {
	s.msg.Text = s.text.String()
	s.msg.Thinking = s.thinking.String()
	return s.msg
}

func mapCompletionsFinishReason(reason string) providers.StopReason {
	switch reason {
	case "stop", "end":
		return providers.StopReasonStop
	case "length":
		return providers.StopReasonLength
	case "function_call", "tool_calls":
		return providers.StopReasonToolUse
	default:
		return providers.StopReasonError
	}
}
