package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/bluespada/ox/internal/core/bus"
	"github.com/bluespada/ox/internal/schema/events"
	"github.com/bluespada/ox/internal/schema/events/payload"
	schemaruntime "github.com/bluespada/ox/internal/schema/runtime"
	schematools "github.com/bluespada/ox/internal/schema/tools"
)

func TestShouldRunHooksInOrderWhenToolSucceeds(t *testing.T) {
	var order []string
	middleware := NewToolMiddleware(ToolHooks{
		Before: func(ctx context.Context, call *ToolCall) (context.Context, error) {
			order = append(order, "before")
			return ctx, nil
		},
		Start:    func(context.Context, *ToolCall) { order = append(order, "start") },
		End:      func(context.Context, *ToolCall) { order = append(order, "end") },
		Error:    func(context.Context, *ToolCall) { order = append(order, "error") },
		Canceled: func(context.Context, *ToolCall) { order = append(order, "canceled") },
		After:    func(context.Context, *ToolCall) { order = append(order, "after") },
	})

	call := &ToolCall{Name: "demo"}
	err := middleware.Run(context.Background(), call, func(context.Context) error {
		order = append(order, "invoke")
		return nil
	})
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if got, want := strings.Join(order, ","), "before,start,invoke,end,after"; got != want {
		t.Fatalf("order = %q, want %q", got, want)
	}
}

func TestShouldRunErrorAndAfterWhenToolFails(t *testing.T) {
	var order []string
	middleware := NewToolMiddleware(ToolHooks{
		Before: func(ctx context.Context, call *ToolCall) (context.Context, error) {
			order = append(order, "before")
			return ctx, nil
		},
		Start:    func(context.Context, *ToolCall) { order = append(order, "start") },
		End:      func(context.Context, *ToolCall) { order = append(order, "end") },
		Error:    func(context.Context, *ToolCall) { order = append(order, "error") },
		Canceled: func(context.Context, *ToolCall) { order = append(order, "canceled") },
		After:    func(context.Context, *ToolCall) { order = append(order, "after") },
	})

	call := &ToolCall{Name: "demo"}
	err := middleware.Run(context.Background(), call, func(context.Context) error {
		order = append(order, "invoke")
		return errors.New("boom")
	})
	if err == nil || err.Error() != "boom" {
		t.Fatalf("Run() error = %v, want boom", err)
	}
	if got, want := strings.Join(order, ","), "before,start,invoke,error,after"; got != want {
		t.Fatalf("order = %q, want %q", got, want)
	}
}

func TestShouldRunCanceledAndAfterWhenContextAlreadyCanceled(t *testing.T) {
	var order []string
	middleware := NewToolMiddleware(ToolHooks{
		Before: func(ctx context.Context, call *ToolCall) (context.Context, error) {
			order = append(order, "before")
			return ctx, nil
		},
		Start:    func(context.Context, *ToolCall) { order = append(order, "start") },
		Canceled: func(context.Context, *ToolCall) { order = append(order, "canceled") },
		After:    func(context.Context, *ToolCall) { order = append(order, "after") },
	})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	call := &ToolCall{Name: "demo"}
	err := middleware.Run(ctx, call, func(context.Context) error {
		order = append(order, "invoke")
		return nil
	})
	if !errors.Is(err, context.Canceled) || !call.Canceled {
		t.Fatalf("Run() error = %v canceled %v, want context.Canceled", err, call.Canceled)
	}
	if got, want := strings.Join(order, ","), "before,canceled,after"; got != want {
		t.Fatalf("order = %q, want %q", got, want)
	}
}

func TestShouldSkipInvokeWhenBeforeCancelsContext(t *testing.T) {
	middleware := NewToolMiddleware(ToolHooks{
		Before: func(ctx context.Context, call *ToolCall) (context.Context, error) {
			canceled, cancel := context.WithCancel(ctx)
			cancel()
			return canceled, nil
		},
	})
	invoked := false
	call := &ToolCall{Name: "demo"}
	err := middleware.Run(context.Background(), call, func(context.Context) error {
		invoked = true
		return nil
	})
	if !errors.Is(err, context.Canceled) || !call.Canceled {
		t.Fatalf("Run() error = %v canceled %v, want canceled", err, call.Canceled)
	}
	if invoked {
		t.Fatal("invoke ran after context was canceled in Before")
	}
}

func TestShouldRunAfterWhenBeforeRejects(t *testing.T) {
	afterRan := false
	middleware := NewToolMiddleware(ToolHooks{
		Before: func(context.Context, *ToolCall) (context.Context, error) {
			return nil, errors.New("denied")
		},
		After: func(context.Context, *ToolCall) { afterRan = true },
	})
	call := &ToolCall{Name: "demo"}
	err := middleware.Run(context.Background(), call, func(context.Context) error { return nil })
	if err == nil || err.Error() != "denied" {
		t.Fatalf("Run() error = %v, want denied", err)
	}
	if !afterRan {
		t.Fatal("After did not run after Before rejected")
	}
}

type blockingTool struct {
	started chan struct{}
}

func (b *blockingTool) Definition() schematools.Tool {
	return schematools.Tool{Name: "blocking", Returns: schemaruntime.String()}
}

func (b *blockingTool) Call(ctx context.Context, _ json.RawMessage) (any, error) {
	close(b.started)
	<-ctx.Done()
	return nil, ctx.Err()
}

func TestShouldCancelRunningToolWhenBusEmitsCancelSignal(t *testing.T) {
	eventBus, err := bus.New(bus.Options{})
	if err != nil {
		t.Fatalf("bus.New() error = %v", err)
	}
	t.Cleanup(func() { _ = eventBus.Shutdown(context.Background()) })
	options := DefaultOptions()
	wireBus(&options, eventBus)
	tool := &blockingTool{started: make(chan struct{})}
	codemode := NewCodemodeTool(&options, nil, tool)

	done := make(chan error, 1)
	go func() {
		_, callErr := codemode.Call(context.Background(), json.RawMessage(`{"code":"await blocking()","status":"block"}`))
		done <- callErr
	}()
	<-tool.started
	if err := eventBus.Emit(events.EventToolCancel, payload.ToolCancelPayload{}); err != nil {
		t.Fatalf("Emit() error = %v", err)
	}
	select {
	case callErr := <-done:
		if callErr == nil {
			t.Fatal("Call() error = nil, want canceled error")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Call() did not stop after cancel signal")
	}
}

func TestShouldEmitLifecycleEventsWhenBusConfigured(t *testing.T) {
	eventBus, err := bus.New(bus.Options{})
	if err != nil {
		t.Fatalf("bus.New() error = %v", err)
	}
	t.Cleanup(func() { _ = eventBus.Shutdown(context.Background()) })
	starts := make(chan payload.ToolCallPayload, 4)
	if err := eventBus.On(events.EventToolStart, func(_ context.Context, event payload.ToolCallPayload) {
		starts <- event
	}); err != nil {
		t.Fatalf("On() error = %v", err)
	}
	options := DefaultOptions()
	wireBus(&options, eventBus)
	codemode := NewCodemodeTool(&options, nil, concatTool{})

	if _, err := codemode.Call(context.Background(), json.RawMessage(`{"code":"await concat(\"a\", \"b\")","status":"concat"}`)); err != nil {
		t.Fatalf("Call() error = %v", err)
	}
	select {
	case event := <-starts:
		if event.Name != "concat" {
			t.Fatalf("start event name = %q, want concat", event.Name)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no tool start event emitted")
	}
}
