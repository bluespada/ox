package agent

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/bluespada/ox/internal/core/runtime"
	"github.com/bluespada/ox/internal/schema/events"
	"github.com/bluespada/ox/internal/schema/transport"
)

// StreamFunc opens a provider stream for one request.
type StreamFunc func(ctx context.Context, req *transport.Request) (transport.Stream, error)

// EventFunc observes provider events as they stream.
type EventFunc func(ev transport.Event) error

// Step is one completed message with its assistant metadata.
type Step struct {
	Message    transport.Message
	Model      string
	StopReason transport.StopReason
	Error      string
	Usage      *transport.Usage
}

// Agent runs provider streams and tool calls for one conversation.
type Agent struct {
	tools          []Tool
	onStep         func(Step) error
	maxOutputChars int
}

// New builds an Agent with the given options.
func New(opts Options) *Agent {
	maxOutputChars := opts.MaxOutputChars
	if maxOutputChars == 0 {
		maxOutputChars = runtime.DefaultMaxOutputChars
	}
	return &Agent{
		tools:          append([]Tool(nil), opts.Tools...),
		onStep:         opts.OnStep,
		maxOutputChars: maxOutputChars,
	}
}

// Run requests completions for base and runs requested tools until the model
// replies without tool calls. base carries model, system, effort, and the
// transcript including the user input; Run replaces Tools and appends each
// assistant and tool message. It returns the completed steps after the user
// input, and no steps when the turn fails so the session stays unchanged.
func (a *Agent) Run(ctx context.Context, stream StreamFunc, base *transport.Request, onEvent EventFunc) ([]Step, error) {
	request := *base
	request.Tools = a.toolDefinitions()
	messages := append([]transport.Message(nil), base.Messages...)
	var steps []Step
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		request.Messages = limitToolMessages(messages, a.maxOutputChars)
		response, err := complete(ctx, stream, &request, onEvent)
		if err != nil {
			return nil, err
		}
		model := response.Model
		if model == "" {
			model = request.Model.ID
		}
		assistant := transport.Message{
			Role:               transport.RoleAssistant,
			Text:               response.Text,
			Reasoning:          response.Reasoning,
			ReasoningSignature: response.ReasoningSignature,
			ReasoningRedacted:  response.ReasoningRedacted,
			ToolCalls:          response.ToolCalls,
		}
		step := Step{
			Message:    assistant,
			Model:      model,
			StopReason: response.StopReason,
			Error:      response.Error,
			Usage:      &response.Usage,
		}
		steps = append(steps, step)
		if a.onStep != nil {
			if err := a.onStep(step); err != nil {
				return nil, err
			}
		}
		messages = append(messages, assistant)
		if len(response.ToolCalls) == 0 {
			return steps, nil
		}
		for i := range response.ToolCalls {
			call := response.ToolCalls[i]
			if onEvent != nil {
				if err := onEvent(transport.Event{Type: events.EventToolCallStart, ToolCall: &call}); err != nil {
					return nil, err
				}
			}
			message, err := a.callTool(ctx, call)
			end := transport.Event{Type: events.EventToolCallEnd, ToolCall: &call, Result: message.Text}
			if message.IsError {
				end.Result = ""
				end.Error = message.Text
			}
			if err != nil && canceled(ctx, err) {
				end.Type = events.EventToolCallCanceled
			}
			if onEvent != nil {
				if err := onEvent(end); err != nil {
					return nil, err
				}
			}
			step := Step{Message: message}
			steps = append(steps, step)
			if a.onStep != nil {
				if err := a.onStep(step); err != nil {
					return nil, err
				}
			}
			messages = append(messages, message)
		}
	}
}

func (a *Agent) toolDefinitions() []transport.Tool {
	if len(a.tools) == 0 {
		return nil
	}
	defs := make([]transport.Tool, 0, len(a.tools))
	for _, tool := range a.tools {
		defs = append(defs, tool.Definition())
	}
	return defs
}

func (a *Agent) callTool(ctx context.Context, call transport.ToolCall) (transport.Message, error) {
	result, err := a.dispatch(ctx, call)
	message := transport.Message{
		Role:       transport.RoleTool,
		ToolCallID: call.ID,
		ToolName:   call.Name,
		Text:       result,
	}
	if err != nil {
		message.Text = err.Error()
		message.IsError = true
	}
	return message, err
}

// canceled reports whether a tool call stopped because its context ended.
func canceled(ctx context.Context, err error) bool {
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil
}

func (a *Agent) dispatch(ctx context.Context, call transport.ToolCall) (string, error) {
	for _, tool := range a.tools {
		if tool.Definition().Name == call.Name {
			return tool.Call(ctx, call.Arguments)
		}
	}
	return "", fmt.Errorf("%w: %q", ErrUnknownTool, call.Name)
}

// complete streams one provider request and returns the final assistant message.
func complete(ctx context.Context, stream StreamFunc, request *transport.Request, onEvent EventFunc) (*transport.AssistantMessage, error) {
	s, err := stream(ctx, request)
	if err != nil {
		return nil, err
	}
	defer func() { _ = s.Close() }()
	var response *transport.AssistantMessage
	for {
		ev, nextErr := s.Next()
		if errors.Is(nextErr, io.EOF) {
			break
		}
		if nextErr != nil {
			return nil, nextErr
		}
		if onEvent != nil {
			if err := onEvent(ev); err != nil {
				return nil, err
			}
		}
		switch ev.Type {
		case events.EventDone:
			if ev.Message != nil {
				response = ev.Message
			}
		case events.EventError:
			if ev.Error != "" {
				return nil, errors.New(ev.Error)
			}
			if ev.Message != nil {
				response = ev.Message
			}
		}
	}
	if response == nil {
		return nil, transport.ErrStreamIncomplete
	}
	if response.StopReason == transport.StopReasonError {
		if response.Error != "" {
			return nil, errors.New(response.Error)
		}
		return nil, transport.ErrStreamIncomplete
	}
	return response, nil
}
