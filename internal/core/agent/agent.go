package agent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync/atomic"
	"time"

	"github.com/bluespada/ox/internal/logger"
	"github.com/bluespada/ox/internal/protocol"
	"github.com/bluespada/ox/internal/runtime"
)

var logScope = logger.NewScope("agent")

// ErrCanceled reports a turn stopped by Agent.Cancel.
var ErrCanceled = errors.New("agent: canceled")

// StreamFunc opens a provider stream for one request.
type StreamFunc func(ctx context.Context, req *protocol.Request) (protocol.Stream, error)

// EventFunc observes provider events as they stream.
type EventFunc func(ev protocol.Event) error

// Step is one completed message with its assistant metadata.
type Step struct {
	Message    protocol.Message
	Model      string
	StopReason protocol.StopReason
	Error      string
	Usage      *protocol.Usage
	// DurationMs is how long a tool call ran; zero for an assistant step.
	DurationMs int64
}

// Agent runs provider streams and tool calls for one conversation.
type Agent struct {
	id             ID
	parent         ID
	tools          []ModelTool
	onStep         func(Step) error
	maxOutputChars int
	steering       *Queue
	followUp       *Queue
	onDelivered    func(mode, text string)
	now            func() time.Time

	turnStop atomic.Pointer[context.CancelFunc]
	canceled atomic.Bool
}

// NewAgents builds an Agent with the given options.
func NewAgents(id ID, opts *Options) *Agent {
	return New(id, opts)
}

// Close stops the agent's running turn when it is removed from the app state
// map.
func (a *Agent) Close() { a.Cancel() }

// Shutdown stops the agent's running turn when the app shuts down.
func (a *Agent) Shutdown() { a.Cancel() }

// New builds an Agent with the given options.
func New(id ID, opts *Options) *Agent {
	maxOutputChars := opts.MaxOutputChars
	if maxOutputChars == 0 {
		maxOutputChars = runtime.DefaultMaxOutputChars
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	return &Agent{
		id:             id,
		parent:         opts.ParentID,
		tools:          append([]ModelTool(nil), opts.Tools...),
		onStep:         opts.OnStep,
		maxOutputChars: maxOutputChars,
		steering:       opts.Steering,
		followUp:       opts.FollowUp,
		onDelivered:    opts.OnDelivered,
		now:            now,
	}
}

// ID returns the agent's ID.
func (a *Agent) ID() ID { return a.id }

// ParentID returns the agent that spawned this one, or empty for a root
// agent. Temporary subagents carry the parent agent's ID here so a menu can
// group them without a separate registry.
func (a *Agent) ParentID() ID { return a.parent }

// Cancel stops the running turn: the current stream and any later request
// end, and Run returns ErrCanceled.
func (a *Agent) Cancel() {
	logScope.Infof("id=%s cancel", a.id)
	a.canceled.Store(true)
	if turnStop := a.turnStop.Load(); turnStop != nil {
		(*turnStop)()
	}
}

// Run requests completions for base and runs requested tools until the model
// replies without tool calls. base carries model, system, effort, and the
// transcript including the user input; Run replaces Tools and appends each
// assistant and tool message.
//
// The loop follows pi's delivery boundaries. Steering messages drain before
// every provider request, so a steer queued while a reply streams or a tool
// runs enters the transcript after that step's assistant message and tool
// results, before the next request. A reply is never cut short by steering.
// Follow-up messages drain only when the loop would otherwise stop: with no
// tool calls left and no steering queued.
//
// Run returns the completed steps after the user input, and no steps when the
// turn fails so the session stays unchanged.
func (a *Agent) Run(ctx context.Context, stream StreamFunc, base *protocol.Request, onEvent EventFunc) ([]Step, error) {
	logScope.Infof("id=%s run start model=%s effort=%s", a.id, base.Model.ID, base.Effort)
	defer logScope.Infof("id=%s run done", a.id)
	request := *base
	request.Tools = a.toolDefinitions()
	messages := append([]protocol.Message(nil), base.Messages...)
	var steps []Step
	pending := a.drainSteering()

	turnCtx, turnStop := context.WithCancel(ctx)
	a.turnStop.Store(&turnStop)
	a.canceled.Store(false)
	defer func() {
		a.turnStop.Store(nil)
		turnStop()
	}()

	for {
		if err := turnCtx.Err(); err != nil {
			return nil, a.turnError(ctx, err)
		}
		if len(pending) > 0 {
			messages = append(messages, pending...)
		}
		request.Messages = runtime.LimitToolMessages(messages, a.maxOutputChars)
		response, err := complete(turnCtx, stream, &request, onEvent)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if a.wasCanceled() {
				return nil, ErrCanceled
			}
			return nil, err
		}
		model := response.Model
		if model == "" {
			model = request.Model.ID
		}
		assistant := protocol.Message{
			Role:               protocol.RoleAssistant,
			Text:               response.Text,
			Reasoning:          response.Reasoning,
			ReasoningSignature: response.ReasoningSignature,
			ReasoningRedacted:  response.ReasoningRedacted,
			ReasoningBlocks:    response.ReasoningBlocks,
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
		for i := range response.ToolCalls {
			call := response.ToolCalls[i]
			if onEvent != nil {
				if err := onEvent(protocol.Event{Type: protocol.EventToolCallStart, ToolCall: &call}); err != nil {
					return nil, err
				}
			}
			started := a.now()
			message, err := a.callTool(turnCtx, call)
			end := protocol.Event{
				Type:       protocol.EventToolCallEnd,
				ToolCall:   &call,
				Result:     message.Text,
				DurationMs: a.now().Sub(started).Milliseconds(),
			}
			if message.IsError {
				end.Result = ""
				end.Error = message.Text
			}
			if err != nil && canceled(turnCtx, err) {
				end.Type = protocol.EventToolCallCanceled
			}
			if onEvent != nil {
				if err := onEvent(end); err != nil {
					return nil, err
				}
			}
			step := Step{Message: message, DurationMs: end.DurationMs}
			steps = append(steps, step)
			if a.onStep != nil {
				if err := a.onStep(step); err != nil {
					return nil, err
				}
			}
			messages = append(messages, message)
		}
		pending = a.drainSteering()
		if len(pending) > 0 || len(response.ToolCalls) > 0 {
			continue
		}
		followUp := a.drainFollowUp()
		if len(followUp) == 0 {
			return steps, nil
		}
		pending = followUp
	}
}

func (a *Agent) wasCanceled() bool { return a.canceled.Load() }

func (a *Agent) turnError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if a.wasCanceled() {
		return ErrCanceled
	}
	return err
}

// drainSteering removes the steering due now and returns them as user messages.
func (a *Agent) drainSteering() []protocol.Message {
	if a.steering == nil {
		return nil
	}
	return a.delivered("steer", a.steering.Drain())
}

// drainFollowUp removes the follow-up due now and returns them as user messages.
func (a *Agent) drainFollowUp() []protocol.Message {
	if a.followUp == nil {
		return nil
	}
	return a.delivered("followup", a.followUp.Drain())
}

func (a *Agent) delivered(mode string, texts []string) []protocol.Message {
	if len(texts) == 0 {
		return nil
	}
	out := make([]protocol.Message, 0, len(texts))
	for _, text := range texts {
		out = append(out, protocol.Message{Role: protocol.RoleUser, Text: text})
		if a.onDelivered != nil {
			a.onDelivered(mode, text)
		}
	}
	return out
}

func (a *Agent) toolDefinitions() []protocol.ToolDefinition {
	if len(a.tools) == 0 {
		return nil
	}
	defs := make([]protocol.ToolDefinition, 0, len(a.tools))
	for _, tool := range a.tools {
		defs = append(defs, tool.Definition())
	}
	return defs
}

func (a *Agent) callTool(ctx context.Context, call protocol.ToolCall) (protocol.Message, error) {
	result, err := a.dispatch(ctx, call)
	message := protocol.Message{
		Role:       protocol.RoleTool,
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

func (a *Agent) dispatch(ctx context.Context, call protocol.ToolCall) (string, error) {
	for _, tool := range a.tools {
		if tool.Definition().Name == call.Name {
			return tool.Call(ctx, call.Arguments)
		}
	}
	return "", fmt.Errorf("%w: %q", ErrUnknownTool, call.Name)
}

// complete streams one provider request and returns the final assistant message.
func complete(ctx context.Context, stream StreamFunc, request *protocol.Request, onEvent EventFunc) (*protocol.AssistantMessage, error) {
	s, err := stream(ctx, request)
	if err != nil {
		return nil, err
	}
	defer func() { _ = s.Close() }()
	var response *protocol.AssistantMessage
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
		case protocol.EventDone:
			if ev.Message != nil {
				response = ev.Message
			}
		case protocol.EventError:
			if ev.Error != "" {
				return nil, errors.New(ev.Error)
			}
			if ev.Message != nil {
				response = ev.Message
			}
		}
	}
	if response == nil {
		return nil, protocol.ErrStreamIncomplete
	}
	if response.StopReason == protocol.StopReasonError {
		if response.Error != "" {
			return nil, errors.New(response.Error)
		}
		return nil, protocol.ErrStreamIncomplete
	}
	return response, nil
}
