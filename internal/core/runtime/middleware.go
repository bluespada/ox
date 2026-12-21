package runtime

import (
	"context"
	"errors"
	"time"

	"github.com/bluespada/ox/internal/core/bus"
	"github.com/bluespada/ox/internal/schema/events"
	"github.com/bluespada/ox/internal/schema/events/payload"
)

// ToolCall is one tool invocation observed by middleware hooks.
type ToolCall struct {
	// Name is the tool name.
	Name string
	// Arguments is the JSON object passed to the tool.
	Arguments []byte
	// Result is the tool result on success.
	Result any
	// Err is the tool error when the call failed.
	Err error
	// Canceled reports that the call stopped because its context ended.
	Canceled bool
	// Duration is the wall time of the call.
	Duration time.Duration
}

// ToolHooks are optional callbacks for one tool call lifecycle. Nil hooks are
// skipped. Before may replace the context or reject the call with an error.
// After always runs last, even when Before rejected or the call was canceled.
type ToolHooks struct {
	Before   func(ctx context.Context, call *ToolCall) (context.Context, error)
	Start    func(ctx context.Context, call *ToolCall)
	End      func(ctx context.Context, call *ToolCall)
	Error    func(ctx context.Context, call *ToolCall)
	Canceled func(ctx context.Context, call *ToolCall)
	After    func(ctx context.Context, call *ToolCall)
}

// ToolMiddleware chains tool lifecycle hooks in registration order.
type ToolMiddleware struct {
	hooks []ToolHooks
}

// NewToolMiddleware returns middleware with the given hooks.
func NewToolMiddleware(hooks ...ToolHooks) *ToolMiddleware {
	return &ToolMiddleware{hooks: append([]ToolHooks(nil), hooks...)}
}

// Use appends hooks to the chain.
func (m *ToolMiddleware) Use(hooks ToolHooks) {
	if m == nil {
		return
	}
	m.hooks = append(m.hooks, hooks)
}

// Run executes one tool call through the hook chain. It returns the invoke
// error, a Before error, or the context error when canceled before Start.
func (m *ToolMiddleware) Run(ctx context.Context, call *ToolCall, invoke func(context.Context) error) error {
	started := time.Now()
	if m != nil {
		for _, hooks := range m.hooks {
			if hooks.Before == nil {
				continue
			}
			next, err := hooks.Before(ctx, call)
			if err != nil {
				call.Err = err
				call.Duration = time.Since(started)
				m.runAfter(ctx, call)
				return err
			}
			if next != nil {
				ctx = next
			}
		}
	}
	if err := ctx.Err(); err != nil {
		call.Err = err
		call.Canceled = true
		call.Duration = time.Since(started)
		m.runCanceled(ctx, call)
		m.runAfter(ctx, call)
		return err
	}
	if m != nil {
		for _, hooks := range m.hooks {
			if hooks.Start != nil {
				hooks.Start(ctx, call)
			}
		}
	}
	err := invoke(ctx)
	call.Duration = time.Since(started)
	if err != nil {
		call.Err = err
		call.Canceled = errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil
		if call.Canceled {
			m.runCanceled(ctx, call)
		} else {
			m.runError(ctx, call)
		}
	} else if m != nil {
		for _, hooks := range m.hooks {
			if hooks.End != nil {
				hooks.End(ctx, call)
			}
		}
	}
	m.runAfter(ctx, call)
	return err
}

func (m *ToolMiddleware) runCanceled(ctx context.Context, call *ToolCall) {
	if m == nil {
		return
	}
	for _, hooks := range m.hooks {
		if hooks.Canceled != nil {
			hooks.Canceled(ctx, call)
		}
	}
}

func (m *ToolMiddleware) runError(ctx context.Context, call *ToolCall) {
	if m == nil {
		return
	}
	for _, hooks := range m.hooks {
		if hooks.Error != nil {
			hooks.Error(ctx, call)
		}
	}
}

func (m *ToolMiddleware) runAfter(ctx context.Context, call *ToolCall) {
	if m == nil {
		return
	}
	for _, hooks := range m.hooks {
		if hooks.After != nil {
			hooks.After(ctx, call)
		}
	}
}

// ToolEventHooks returns hooks that emit tool lifecycle events on the bus.
func ToolEventHooks(eventsBus *bus.Bus) ToolHooks {
	emit := func(name string, call *ToolCall) {
		if eventsBus == nil {
			return
		}
		event := payload.ToolCallPayload{
			Name:       call.Name,
			Arguments:  call.Arguments,
			DurationMs: call.Duration.Milliseconds(),
			Canceled:   call.Canceled,
		}
		if call.Err != nil {
			event.Error = call.Err.Error()
		} else if text, ok := call.Result.(string); ok {
			event.Result = text
		}
		_ = eventsBus.Emit(name, event)
	}
	return ToolHooks{
		Before: func(_ context.Context, call *ToolCall) (context.Context, error) {
			emit(events.EventToolBefore, call)
			return nil, nil
		},
		Start:    func(_ context.Context, call *ToolCall) { emit(events.EventToolStart, call) },
		End:      func(_ context.Context, call *ToolCall) { emit(events.EventToolEnd, call) },
		Error:    func(_ context.Context, call *ToolCall) { emit(events.EventToolError, call) },
		Canceled: func(_ context.Context, call *ToolCall) { emit(events.EventToolCanceled, call) },
		After:    func(_ context.Context, call *ToolCall) { emit(events.EventToolAfter, call) },
	}
}
