package anthropiccompat

import (
	"context"
	"encoding/json"
	"io"
	"strings"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/packages/ssestream"

	"github.com/bluespada/ox/internal/protocol"
)

type anthropicBlockState struct {
	kind           string
	startInput     any
	deltas         strings.Builder
	toolID         string
	toolName       string
	thinking       strings.Builder
	signature      strings.Builder
	reasoningIndex int
}

type messagesStream struct {
	ctx                context.Context
	stream             *ssestream.Stream[anthropic.MessageStreamEventUnion]
	msg                protocol.AssistantMessage
	text               strings.Builder
	reasoning          strings.Builder
	reasoningSignature strings.Builder
	reasoningBlocks    []protocol.ReasoningBlock
	blocks             map[int64]*anthropicBlockState
	pending            []protocol.StreamEvent
	done               bool
}

func (c *Client) StreamMessages(ctx context.Context, req *protocol.Request) (protocol.Stream, error) {
	if err := c.validate(); err != nil {
		return nil, err
	}
	params, err := buildMessagesParams(req)
	if err != nil {
		return nil, err
	}
	stream := c.sdk.Messages.NewStreaming(ctx, params)
	if err := mapAnthropicError(stream.Err()); err != nil {
		_ = stream.Close()
		return nil, err
	}
	return &messagesStream{
		ctx:    ctx,
		stream: stream,
		msg:    protocol.AssistantMessage{Model: req.Model.ID},
		blocks: map[int64]*anthropicBlockState{},
	}, nil
}

func buildMessagesParams(req *protocol.Request) (anthropic.MessageNewParams, error) {
	enabled, err := reasoningEnabled(req.Effort)
	if err != nil {
		return anthropic.MessageNewParams{}, err
	}
	maxTokens := req.Model.MaxOutput
	if maxTokens <= 0 {
		maxTokens = defaultMaxTokens
	}
	thinking := req.Model.Reasoning && enabled
	params := anthropic.MessageNewParams{
		Model:     req.Model.ID,
		MaxTokens: int64(maxTokens),
		Messages:  messagesParams(req.Messages, thinking),
	}
	if req.System != "" {
		params.System = []anthropic.TextBlockParam{{Text: req.System}}
	}
	if thinking {
		params.Thinking = anthropic.ThinkingConfigParamUnion{
			OfAdaptive: &anthropic.ThinkingConfigAdaptiveParam{},
		}
		if effort := outputConfigEffort(req.Effort); effort != "" {
			params.OutputConfig = anthropic.OutputConfigParam{Effort: effort}
		}
	} else if req.Temperature != nil {
		params.Temperature = anthropic.Float(*req.Temperature)
	}
	if len(req.Tools) > 0 {
		params.Tools = toolsParams(req.Tools)
	}
	return params, nil
}

// userBlocks builds one user message's content: text then each attached image.
func userBlocks(msg *protocol.Message) []anthropic.ContentBlockParamUnion {
	blocks := make([]anthropic.ContentBlockParamUnion, 0, len(msg.Images)+1)
	if msg.Text != "" {
		blocks = append(blocks, anthropic.NewTextBlock(msg.Text))
	}
	for i := range msg.Images {
		img := msg.Images[i]
		switch {
		case img.URL != "":
			blocks = append(blocks, anthropic.NewImageBlock(anthropic.URLImageSourceParam{URL: img.URL}))
		case img.Data != "":
			mediaType := img.MediaType
			if mediaType == "" {
				mediaType = "image/png"
			}
			blocks = append(blocks, anthropic.NewImageBlockBase64(mediaType, img.Data))
		}
	}
	return blocks
}

func messagesParams(messages []protocol.Message, includeReasoning bool) []anthropic.MessageParam {
	out := make([]anthropic.MessageParam, 0, len(messages))
	for i := 0; i < len(messages); i++ {
		msg := &messages[i]
		switch msg.Role {
		case protocol.RoleUser:
			blocks := userBlocks(msg)
			if len(blocks) == 0 {
				continue
			}
			out = append(out, anthropic.NewUserMessage(blocks...))
		case protocol.RoleAssistant:
			blocks := assistantBlocks(msg, includeReasoning)
			if len(blocks) == 0 {
				continue
			}
			out = append(out, anthropic.NewAssistantMessage(blocks...))
		case protocol.RoleTool:
			blocks := make([]anthropic.ContentBlockParamUnion, 0, 1)
			j := i
			for j < len(messages) && messages[j].Role == protocol.RoleTool {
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

func assistantBlocks(msg *protocol.Message, includeReasoning bool) []anthropic.ContentBlockParamUnion {
	blocks := make([]anthropic.ContentBlockParamUnion, 0, len(msg.ToolCalls)+len(msg.ReasoningBlocks)+2)
	if includeReasoning {
		for _, part := range msg.ReasoningBlocks {
			if part.Redacted {
				if part.Data != "" {
					blocks = append(blocks, anthropic.NewRedactedThinkingBlock(part.Data))
				}
				continue
			}
			if part.Signature != "" {
				blocks = append(blocks, anthropic.NewThinkingBlock(part.Signature, part.Text))
			}
		}
		if len(msg.ReasoningBlocks) == 0 {
			if msg.ReasoningRedacted && msg.ReasoningSignature != "" {
				blocks = append(blocks, anthropic.NewRedactedThinkingBlock(msg.ReasoningSignature))
			} else if msg.ReasoningSignature != "" {
				blocks = append(blocks, anthropic.NewThinkingBlock(msg.ReasoningSignature, msg.Reasoning))
			}
		}
	}
	if msg.Text != "" {
		blocks = append(blocks, anthropic.NewTextBlock(msg.Text))
	}
	for _, call := range msg.ToolCalls {
		blocks = append(blocks, anthropic.NewToolUseBlock(call.ID, parametersMap(call.Arguments), call.Name))
	}
	return blocks
}

func toolsParams(tools []protocol.ToolDefinition) []anthropic.ToolUnionParam {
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

func outputConfigEffort(effort string) anthropic.OutputConfigEffort {
	switch effort {
	case "minimal", "low":
		return anthropic.OutputConfigEffortLow
	case "medium":
		return anthropic.OutputConfigEffortMedium
	case "high":
		return anthropic.OutputConfigEffortHigh
	case "xhigh":
		return anthropic.OutputConfigEffortXhigh
	case "max":
		return anthropic.OutputConfigEffortMax
	default:
		return ""
	}
}

func (s *messagesStream) Next() (protocol.StreamEvent, error) {
	for {
		if len(s.pending) > 0 {
			ev := s.pending[0]
			s.pending = s.pending[1:]
			return ev, nil
		}
		if s.done {
			return protocol.StreamEvent{}, io.EOF
		}
		if !s.stream.Next() {
			if s.ctx.Err() != nil {
				return protocol.StreamEvent{}, s.ctx.Err()
			}
			if err := s.stream.Err(); err != nil {
				if message, ok := anthropicEventError(err); ok {
					s.msg.StopReason = protocol.StopReasonError
					s.msg.Error = message
					msg := s.snapshot()
					s.pending = append(s.pending, protocol.StreamEvent{Type: protocol.EventError, Error: message, Message: &msg})
					s.done = true
					continue
				}
				return protocol.StreamEvent{}, mapAnthropicError(err)
			}
			return protocol.StreamEvent{}, protocol.ErrStreamIncomplete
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
		s.msg.Usage = protocol.Usage{
			Input:        int(usage.InputTokens),
			Output:       int(usage.OutputTokens),
			CacheRead:    int(usage.CacheReadInputTokens),
			CacheWrite:   int(usage.CacheCreationInputTokens),
			CacheWrite1h: optionalInt(int(usage.CacheCreation.Ephemeral1hInputTokens), usage.CacheCreation.JSON.Ephemeral1hInputTokens.Valid()),
			Reasoning:    optionalInt(int(usage.OutputTokensDetails.ThinkingTokens), usage.OutputTokensDetails.JSON.ThinkingTokens.Valid()),
		}
		s.emitUsage()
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
		s.emitUsage()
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
			s.pending = append(s.pending, protocol.StreamEvent{Type: protocol.EventTextDelta, Delta: block.Text})
		}
	case "thinking":
		state.reasoningIndex = len(s.reasoningBlocks)
		if block.Signature != "" {
			state.signature.WriteString(block.Signature)
			s.reasoningSignature.WriteString(block.Signature)
		}
		if block.Thinking != "" {
			state.thinking.WriteString(block.Thinking)
			s.reasoning.WriteString(block.Thinking)
			s.pending = append(s.pending, protocol.StreamEvent{Type: protocol.EventReasoningDelta, Delta: block.Thinking})
		}
		s.reasoningBlocks = append(s.reasoningBlocks, protocol.ReasoningBlock{Text: state.thinking.String(), Signature: state.signature.String()})
	case "redacted_thinking":
		s.msg.ReasoningRedacted = true
		s.reasoning.WriteString(redactedReasoning)
		s.reasoningSignature.WriteString(block.Data)
		state.reasoningIndex = len(s.reasoningBlocks)
		s.reasoningBlocks = append(s.reasoningBlocks, protocol.ReasoningBlock{Redacted: true, Data: block.Data})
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
			s.pending = append(s.pending, protocol.StreamEvent{Type: protocol.EventTextDelta, Delta: delta.Text})
		}
	case "thinking_delta":
		if delta.Thinking != "" {
			state.thinking.WriteString(delta.Thinking)
			s.reasoning.WriteString(delta.Thinking)
			if state.reasoningIndex < len(s.reasoningBlocks) {
				s.reasoningBlocks[state.reasoningIndex].Text = state.thinking.String()
			}
			s.pending = append(s.pending, protocol.StreamEvent{Type: protocol.EventReasoningDelta, Delta: delta.Thinking})
		}
	case "signature_delta":
		state.signature.WriteString(delta.Signature)
		s.reasoningSignature.WriteString(delta.Signature)
		if state.reasoningIndex < len(s.reasoningBlocks) {
			s.reasoningBlocks[state.reasoningIndex].Signature = state.signature.String()
		}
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
	call := protocol.ToolCall{
		ID:             state.toolID,
		Name:           state.toolName,
		Arguments:      args,
		ArgumentsError: argsErr,
	}
	s.msg.ToolCalls = append(s.msg.ToolCalls, call)
	ev := call
	s.pending = append(s.pending, protocol.StreamEvent{Type: protocol.EventToolCall, ToolCall: &ev})
}

func (s *messagesStream) finish() {
	if s.msg.StopReason == "" {
		s.msg.StopReason = protocol.StopReasonStop
	}
	msg := s.snapshot()
	if msg.StopReason == protocol.StopReasonError {
		s.pending = append(s.pending, protocol.StreamEvent{Type: protocol.EventError, Error: msg.Error, Message: &msg})
	} else {
		s.pending = append(s.pending, protocol.StreamEvent{Type: protocol.EventDone, Message: &msg})
	}
	s.done = true
}

func (s *messagesStream) snapshot() protocol.AssistantMessage {
	s.msg.Text = s.text.String()
	s.msg.Reasoning = s.reasoning.String()
	s.msg.ReasoningSignature = s.reasoningSignature.String()
	s.msg.ReasoningBlocks = append([]protocol.ReasoningBlock(nil), s.reasoningBlocks...)
	s.msg.Usage.TotalTokens = s.msg.Usage.Input + s.msg.Usage.Output + s.msg.Usage.CacheRead + s.msg.Usage.CacheWrite
	return s.msg
}

// emitUsage queues a live usage event with the running token counts so the
// UI can show input and output tokens before the step ends.
func (s *messagesStream) emitUsage() {
	usage := s.msg.Usage
	s.pending = append(s.pending, protocol.StreamEvent{Type: protocol.EventUsage, Usage: &usage})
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
	if usage.OutputTokensDetails.JSON.ThinkingTokens.Valid() {
		s.msg.Usage.Reasoning = optionalInt(int(usage.OutputTokensDetails.ThinkingTokens), true)
	}
	if field, ok := usage.JSON.ExtraFields["cache_creation"]; ok && field.Valid() {
		var creation struct {
			Ephemeral1hInputTokens *int `json:"ephemeral_1h_input_tokens"`
		}
		if err := json.Unmarshal([]byte(field.Raw()), &creation); err == nil && creation.Ephemeral1hInputTokens != nil {
			s.msg.Usage.CacheWrite1h = optionalInt(*creation.Ephemeral1hInputTokens, true)
		}
	}
}

func optionalInt(value int, ok bool) *int {
	if !ok {
		return nil
	}
	return &value
}

func mapStopReason(reason string) (stop protocol.StopReason, message string) {
	switch reason {
	case "end_turn", "stop_sequence", "pause_turn":
		return protocol.StopReasonStop, ""
	case "max_tokens":
		return protocol.StopReasonLength, ""
	case "tool_use":
		return protocol.StopReasonToolUse, ""
	default:
		return protocol.StopReasonError, "unsupported stop reason: " + reason
	}
}
