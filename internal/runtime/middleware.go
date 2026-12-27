package runtime

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/bluespada/ox/internal/logger"
	"github.com/bluespada/ox/internal/protocol"
)

var toolLog = logger.NewScope("runtime/tool")

// toolLogHooks logs each tool call lifecycle: before the call starts, its
// outcome (done, error, or canceled), and after all hooks finish. The inner
// tools codemode calls go through the same chain as model tools.
func toolLogHooks() ToolHooks {
	return ToolHooks{
		Before: func(_ context.Context, call *ToolCall) (context.Context, error) {
			toolLog.Infof("before tool=%s args=%d bytes", call.Name, len(call.Arguments))
			return nil, nil
		},
		Start: func(_ context.Context, call *ToolCall) {
			toolLog.Debugf("start tool=%s", call.Name)
		},
		End: func(_ context.Context, call *ToolCall) {
			toolLog.Infof("after tool=%s duration=%s result=%d bytes", call.Name, call.Duration.Round(time.Millisecond), resultBytes(call.Result))
		},
		Error: func(_ context.Context, call *ToolCall) {
			toolLog.Errorf("after tool=%s duration=%s error=%v", call.Name, call.Duration.Round(time.Millisecond), call.Err)
		},
		Canceled: func(_ context.Context, call *ToolCall) {
			toolLog.Warnf("after tool=%s duration=%s canceled err=%v", call.Name, call.Duration.Round(time.Millisecond), call.Err)
		},
		After: func(_ context.Context, call *ToolCall) {
			toolLog.Debugf("post tool=%s duration=%s canceled=%t", call.Name, call.Duration.Round(time.Millisecond), call.Canceled)
		},
	}
}

func resultBytes(result any) int {
	switch value := result.(type) {
	case nil:
		return 0
	case string:
		return len(value)
	default:
		return len(fmt.Sprint(value))
	}
}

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

// ToolEventHooks returns hooks that emit tool lifecycle events through
// emitter.
func ToolEventHooks(emitter EventEmitter) ToolHooks {
	emit := func(name protocol.Topic, call *ToolCall) {
		if emitter == nil {
			return
		}
		event := protocol.ToolPayload{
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
		emitter.Emit(name, event)
	}
	return ToolHooks{
		Before: func(_ context.Context, call *ToolCall) (context.Context, error) {
			emit(protocol.TopicToolBefore, call)
			return nil, nil
		},
		Start:    func(_ context.Context, call *ToolCall) { emit(protocol.TopicToolStart, call) },
		End:      func(_ context.Context, call *ToolCall) { emit(protocol.TopicToolEnd, call) },
		Error:    func(_ context.Context, call *ToolCall) { emit(protocol.TopicToolError, call) },
		Canceled: func(_ context.Context, call *ToolCall) { emit(protocol.TopicToolCanceled, call) },
		After:    func(_ context.Context, call *ToolCall) { emit(protocol.TopicToolAfter, call) },
	}
}
