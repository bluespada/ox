package anthropiccompat

import (
	"context"
	"encoding/json"
	"io"
	"strings"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/packages/ssestream"

	"github.com/bluespada/ox/internal/providers"
)

type anthropicBlockState struct {
	kind       string
	startInput any
	deltas     strings.Builder
	toolID     string
	toolName   string
}

type messagesStream struct {
	ctx       context.Context
	stream    *ssestream.Stream[anthropic.MessageStreamEventUnion]
	msg       providers.AssistantMessage
	text      strings.Builder
	thinking  strings.Builder
	signature strings.Builder
	blocks    map[int64]*anthropicBlockState
	pending   []providers.Event
	done      bool
}

func (c *Client) StreamMessages(ctx context.Context, req *providers.Request) (providers.Stream, error) {
	if err := c.validate(); err != nil {
		return nil, err
	}
	stream := c.sdk.Messages.NewStreaming(ctx, buildMessagesParams(req))
	if err := mapAnthropicError(stream.Err()); err != nil {
		_ = stream.Close()
		return nil, err
	}
	return &messagesStream{
		ctx:    ctx,
		stream: stream,
		msg:    providers.AssistantMessage{Model: req.Model.ID},
		blocks: map[int64]*anthropicBlockState{},
	}, nil
}

func buildMessagesParams(req *providers.Request) anthropic.MessageNewParams {
	maxTokens := req.Model.MaxOutput
	if maxTokens <= 0 {
		maxTokens = defaultMaxTokens
	}
	budget := 0
	if req.Model.Reasoning && reasoningEnabled(req.Effort) {
		budget = thinkingBudget(req.Effort)
		if room := maxTokens - minAnswerTokens; budget > room {
			budget = room
		}
		if budget < minAnswerTokens {
			budget = 0
		}
	}
	params := anthropic.MessageNewParams{
		Model:     req.Model.ID,
		MaxTokens: int64(maxTokens),
		Messages:  messagesParams(req.Messages),
	}
	if req.System != "" {
		params.System = []anthropic.TextBlockParam{{Text: req.System}}
	}
	if budget > 0 {
		params.Thinking = anthropic.ThinkingConfigParamUnion{
			OfEnabled: &anthropic.ThinkingConfigEnabledParam{BudgetTokens: int64(budget)},
		}
	} else if req.Temperature != nil {
		params.Temperature = anthropic.Float(*req.Temperature)
	}
	if len(req.Tools) > 0 {
		params.Tools = toolsParams(req.Tools)
	}
	return params
}

func messagesParams(messages []providers.Message) []anthropic.MessageParam {
	out := make([]anthropic.MessageParam, 0, len(messages))
	for i := 0; i < len(messages); i++ {
		msg := &messages[i]
		switch msg.Role {
		case providers.RoleUser:
			if msg.Text == "" {
				continue
			}
			out = append(out, anthropic.NewUserMessage(anthropic.NewTextBlock(msg.Text)))
		case providers.RoleAssistant:
			blocks := assistantBlocks(msg)
			if len(blocks) == 0 {
				continue
			}
			out = append(out, anthropic.NewAssistantMessage(blocks...))
		case providers.RoleTool:
			blocks := make([]anthropic.ContentBlockParamUnion, 0, 1)
			j := i
			for j < len(messages) && messages[j].Role == providers.RoleTool {
				toolMsg := &messages[j]
				content := toolMsg.Text
				if content == "" {
					content = noToolOutput
				}
				blocks = append(blocks, anthropic.NewToolResultBlock(toolMsg.ToolCallID, content, toolMsg.IsError))
				j++
			}
			i = j - 1
			out = append(out, anthropic.NewUserMessage(blocks...))
		}
	}
	return out
}

func assistantBlocks(msg *providers.Message) []anthropic.ContentBlockParamUnion {
	blocks := make([]anthropic.ContentBlockParamUnion, 0, len(msg.ToolCalls)+2)
	if msg.ThinkingRedacted && msg.ThinkingSignature != "" {
		blocks = append(blocks, anthropic.NewRedactedThinkingBlock(msg.ThinkingSignature))
	} else if msg.ThinkingSignature != "" {
		blocks = append(blocks, anthropic.NewThinkingBlock(msg.ThinkingSignature, msg.Thinking))
	}
	if msg.Text != "" {
		blocks = append(blocks, anthropic.NewTextBlock(msg.Text))
	}
	for _, call := range msg.ToolCalls {
		blocks = append(blocks, anthropic.NewToolUseBlock(call.ID, parametersMap(call.Arguments), call.Name))
	}
	return blocks
}

func toolsParams(tools []providers.Tool) []anthropic.ToolUnionParam {
	out := make([]anthropic.ToolUnionParam, 0, len(tools))
	for _, tool := range tools {
		toolParam := anthropic.ToolParam{
			Name:        tool.Name,
			InputSchema: toolInputSchema(tool.Parameters),
		}
		if tool.Description != "" {
			toolParam.Description = anthropic.String(tool.Description)
		}
		out = append(out, anthropic.ToolUnionParam{OfTool: &toolParam})
	}
	return out
}

func toolInputSchema(raw json.RawMessage) anthropic.ToolInputSchemaParam {
	schema := anthropic.ToolInputSchemaParam{Properties: map[string]any{}}
	if len(raw) == 0 {
		return schema
	}
	var fields map[string]any
	if err := json.Unmarshal(raw, &fields); err != nil {
		return schema
	}
	for key, value := range fields {
		switch key {
		case "type":
		case "properties":
			if props, ok := value.(map[string]any); ok {
				schema.Properties = props
			}
		case "required":
			if items, ok := value.([]any); ok {
				required := make([]string, 0, len(items))
				for _, item := range items {
					if name, ok := item.(string); ok {
						required = append(required, name)
					}
				}
				schema.Required = required
			}
		default:
			if schema.ExtraFields == nil {
				schema.ExtraFields = map[string]any{}
			}
			schema.ExtraFields[key] = value
		}
	}
	return schema
}

func thinkingBudget(effort string) int {
	switch effort {
	case "minimal":
		return 1024
	case "low":
		return 2048
	case "medium":
		return 4096
	case "high":
		return 8192
	case "xhigh", "max":
		return 16384
	default:
		return 0
	}
}

func (s *messagesStream) Next() (providers.Event, error) {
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
				if message, ok := anthropicEventError(err); ok {
					s.msg.StopReason = providers.StopReasonError
					s.msg.Error = message
					msg := s.snapshot()
					s.pending = append(s.pending, providers.Event{Type: providers.EventError, Error: message, Message: &msg})
					s.done = true
					continue
				}
				return providers.Event{}, mapAnthropicError(err)
			}
			return providers.Event{}, providers.ErrStreamIncomplete
		}
		current := s.stream.Current()
		s.handle(&current)
	}
}

func (s *messagesStream) Close() error {
	s.done = true
	return s.stream.Close()
}

func (s *messagesStream) handle(event *anthropic.MessageStreamEventUnion) {
	switch event.Type {
	case "message_start":
		if event.Message.ID != "" {
			s.msg.ID = event.Message.ID
		}
		if event.Message.Model != "" {
			s.msg.Model = event.Message.Model
		}
		usage := event.Message.Usage
		s.msg.Usage = providers.Usage{
			Input:      int(usage.InputTokens),
			Output:     int(usage.OutputTokens),
			CacheRead:  int(usage.CacheReadInputTokens),
			CacheWrite: int(usage.CacheCreationInputTokens),
		}
	case "content_block_start":
		s.startBlock(event.Index, &event.ContentBlock)
	case "content_block_delta":
		s.applyDelta(event.Index, &event.Delta)
	case "content_block_stop":
		s.stopBlock(event.Index)
	case "message_delta":
		if event.Delta.StopReason != "" {
			s.msg.StopReason, s.msg.Error = mapStopReason(string(event.Delta.StopReason))
		}
		s.applyDeltaUsage(&event.Usage)
	case "message_stop":
		s.finish()
	}
}

func (s *messagesStream) startBlock(index int64, block *anthropic.ContentBlockStartEventContentBlockUnion) {
	state := &anthropicBlockState{
		kind:       block.Type,
		startInput: block.Input,
		toolID:     block.ID,
		toolName:   block.Name,
	}
	s.blocks[index] = state
	switch block.Type {
	case "text":
		if block.Text != "" {
			s.text.WriteString(block.Text)
			s.pending = append(s.pending, providers.Event{Type: providers.EventTextDelta, Delta: block.Text})
		}
	case "thinking":
		if block.Signature != "" {
			s.signature.WriteString(block.Signature)
		}
		if block.Thinking != "" {
			s.thinking.WriteString(block.Thinking)
			s.pending = append(s.pending, providers.Event{Type: providers.EventThinkingDelta, Delta: block.Thinking})
		}
	case "redacted_thinking":
		s.msg.ThinkingRedacted = true
		s.thinking.WriteString(redactedThinking)
		s.signature.WriteString(block.Data)
	case "tool_use":
		state.startInput = block.Input
	}
}

func (s *messagesStream) applyDelta(index int64, delta *anthropic.MessageStreamEventUnionDelta) {
	state := s.blocks[index]
	if state == nil {
		return
	}
	switch delta.Type {
	case "text_delta":
		if delta.Text != "" {
			s.text.WriteString(delta.Text)
			s.pending = append(s.pending, providers.Event{Type: providers.EventTextDelta, Delta: delta.Text})
		}
	case "thinking_delta":
		if delta.Thinking != "" {
			s.thinking.WriteString(delta.Thinking)
			s.pending = append(s.pending, providers.Event{Type: providers.EventThinkingDelta, Delta: delta.Thinking})
		}
	case "signature_delta":
		s.signature.WriteString(delta.Signature)
	case "input_json_delta":
		state.deltas.WriteString(delta.PartialJSON)
	}
}

func (s *messagesStream) stopBlock(index int64) {
	state := s.blocks[index]
	if state == nil {
		return
	}
	delete(s.blocks, index)
	if state.kind != "tool_use" {
		return
	}
	raw := state.deltas.String()
	if raw == "" && state.startInput != nil {
		if data, err := json.Marshal(state.startInput); err == nil {
			raw = string(data)
		}
	}
	args, argsErr := toolArguments([]byte(raw))
	call := providers.ToolCall{
		ID:             state.toolID,
		Name:           state.toolName,
		Arguments:      args,
		ArgumentsError: argsErr,
	}
	s.msg.ToolCalls = append(s.msg.ToolCalls, call)
	ev := call
	s.pending = append(s.pending, providers.Event{Type: providers.EventToolCall, ToolCall: &ev})
}

func (s *messagesStream) finish() {
	if s.msg.StopReason == "" {
		s.msg.StopReason = providers.StopReasonStop
	}
	msg := s.snapshot()
	if msg.StopReason == providers.StopReasonError {
		s.pending = append(s.pending, providers.Event{Type: providers.EventError, Error: msg.Error, Message: &msg})
	} else {
		s.pending = append(s.pending, providers.Event{Type: providers.EventDone, Message: &msg})
	}
	s.done = true
}

func (s *messagesStream) snapshot() providers.AssistantMessage {
	s.msg.Text = s.text.String()
	s.msg.Thinking = s.thinking.String()
	s.msg.ThinkingSignature = s.signature.String()
	s.msg.Usage.Total = s.msg.Usage.Input + s.msg.Usage.Output + s.msg.Usage.CacheRead + s.msg.Usage.CacheWrite
	return s.msg
}

func (s *messagesStream) applyDeltaUsage(usage *anthropic.MessageDeltaUsage) {
	if usage.JSON.InputTokens.Valid() {
		s.msg.Usage.Input = int(usage.InputTokens)
	}
	if usage.JSON.OutputTokens.Valid() {
		s.msg.Usage.Output = int(usage.OutputTokens)
	}
	if usage.JSON.CacheReadInputTokens.Valid() {
		s.msg.Usage.CacheRead = int(usage.CacheReadInputTokens)
	}
	if usage.JSON.CacheCreationInputTokens.Valid() {
		s.msg.Usage.CacheWrite = int(usage.CacheCreationInputTokens)
	}
}

func mapStopReason(reason string) (stop providers.StopReason, message string) {
	switch reason {
	case "end_turn", "stop_sequence", "pause_turn":
		return providers.StopReasonStop, ""
	case "max_tokens":
		return providers.StopReasonLength, ""
	case "tool_use":
		return providers.StopReasonToolUse, ""
	default:
		return providers.StopReasonError, "unsupported stop reason: " + reason
	}
}
