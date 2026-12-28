package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"
	"unsafe"

	"github.com/bluespada/qjs"

	"github.com/bluespada/ox/internal/core/bus"
	"github.com/bluespada/ox/internal/protocol"
	"github.com/bluespada/ox/internal/tools"
)

type lifecycleKey struct{}

type namelessTool struct{}

func (namelessTool) Definition() tools.FunctionDefinition {
	return tools.FunctionDefinition{Returns: protocol.String()}
}

func (namelessTool) Call(context.Context, json.RawMessage) (any, error) { return "x", nil }

type nilResultTool struct{}

func (nilResultTool) Definition() tools.FunctionDefinition {
	return tools.FunctionDefinition{Name: "nothing", Returns: protocol.Any()}
}

func (nilResultTool) Call(context.Context, json.RawMessage) (any, error) { return nil, nil } //nolint:nilnil // deliberately returns no result

type pointerProxyTool struct{}

func (pointerProxyTool) Definition() tools.FunctionDefinition {
	return tools.FunctionDefinition{Name: "make_pointer_proxy", Returns: protocol.Proxy()}
}

func (pointerProxyTool) Call(context.Context, json.RawMessage) (any, error) {
	return &protocol.ProxyValue{Value: &struct{ Name string }{Name: "opaque"}}, nil
}

type nilPointerProxyTool struct{}

func (nilPointerProxyTool) Definition() tools.FunctionDefinition {
	return tools.FunctionDefinition{Name: "make_nil_proxy", Returns: protocol.Proxy()}
}

func (nilPointerProxyTool) Call(context.Context, json.RawMessage) (any, error) {
	var proxy *protocol.ProxyValue
	return proxy, nil
}

type unsafePointerTool struct{}

func (unsafePointerTool) Definition() tools.FunctionDefinition {
	return tools.FunctionDefinition{Name: "unsafe_value", Returns: protocol.Any()}
}

func (unsafePointerTool) Call(context.Context, json.RawMessage) (any, error) {
	value := 1
	return unsafe.Pointer(&value), nil
}

func TestShouldReuseSameRuntimeWhenCallReturns(t *testing.T) {
	tool := testCodemodeTool(nil)
	t.Cleanup(tool.Close)

	if _, err := callCodemode(t, tool, context.Background(), "1", 0); err != nil {
		t.Fatalf("first Call() error = %v", err)
	}
	first := tool.currentRuntime()
	if _, err := callCodemode(t, tool, context.Background(), "2", 0); err != nil {
		t.Fatalf("second Call() error = %v", err)
	}
	if tool.currentRuntime() != first {
		t.Error("tool.currentRuntime() changed between calls, want the same runtime instance reused")
	}
}

func TestShouldKeepSameRuntimeWhenTimedCallCompletes(t *testing.T) {
	tool := testCodemodeTool(nil)
	t.Cleanup(tool.Close)

	if _, err := callCodemode(t, tool, context.Background(), "1", 250); err != nil {
		t.Fatalf("first Call() error = %v", err)
	}
	first := tool.currentRuntime()
	if _, err := callCodemode(t, tool, context.Background(), "2", 250); err != nil {
		t.Fatalf("second Call() error = %v", err)
	}
	if tool.currentRuntime() != first {
		t.Error("tool.currentRuntime() changed after in-time timed call, want reuse")
	}
}

func TestShouldReplaceRuntimePointerWhenTimedCallTimesOut(t *testing.T) {
	tool := testCodemodeTool(nil)
	t.Cleanup(tool.Close)

	if _, err := callCodemode(t, tool, context.Background(), "1", 0); err != nil {
		t.Fatalf("first Call() error = %v", err)
	}
	first := tool.currentRuntime()
	if _, err := callCodemode(t, tool, context.Background(), "while (true) {}", 10); !errors.Is(err, qjs.ErrExecutionTimeout) {
		t.Fatalf("timed Call() error = %v, want qjs.ErrExecutionTimeout", err)
	}
	if tool.currentRuntime() == first {
		t.Error("tool.currentRuntime() kept the timed-out runtime, want it dropped")
	}
}

func TestShouldReturnFallbackContextWhenNoCallActive(t *testing.T) {
	tool := testCodemodeTool(nil)
	t.Cleanup(tool.Close)
	fallback := context.WithValue(context.Background(), lifecycleKey{}, "fallback")

	if got := tool.activeContext(fallback); got != fallback {
		t.Errorf("activeContext() = %v, want fallback when no call is active", got)
	}
}

func TestShouldIgnoreCancelSignalWhenNoCallActive(t *testing.T) {
	eventBus, err := bus.New(bus.Options{})
	if err != nil {
		t.Fatalf("bus.New() error = %v", err)
	}
	t.Cleanup(func() { _ = eventBus.Shutdown(context.Background()) })
	options := DefaultOptions()
	wireBus(&options, eventBus)
	tool := NewCodemodeTool(&options, nil)
	t.Cleanup(tool.Close)

	if err := eventBus.Emit(string(protocol.TopicToolCancel), protocol.ToolCancelPayload{Name: "any"}); err != nil {
		t.Fatalf("Emit() error = %v", err)
	}
	got, err := callCodemode(t, tool, context.Background(), "1 + 1", 0)
	if err != nil || got != "2" {
		t.Fatalf("Call() after idle cancel = %q err=%v, want 2", got, err)
	}
}

func TestShouldIgnoreCancelSignalWhenSignalNamesAnotherTool(t *testing.T) {
	eventBus, err := bus.New(bus.Options{})
	if err != nil {
		t.Fatalf("bus.New() error = %v", err)
	}
	t.Cleanup(func() { _ = eventBus.Shutdown(context.Background()) })
	options := DefaultOptions()
	wireBus(&options, eventBus)
	blocking := &blockingTool{started: make(chan struct{})}
	tool := NewCodemodeTool(&options, nil, blocking)
	t.Cleanup(tool.Close)

	done := make(chan error, 1)
	go func() {
		_, callErr := tool.Call(context.Background(), json.RawMessage("{\"code\":\"await blocking()\",\"status\":\"block\"}"))
		done <- callErr
	}()
	<-blocking.started
	if err := eventBus.Emit(string(protocol.TopicToolCancel), protocol.ToolCancelPayload{Name: "other"}); err != nil {
		t.Fatalf("Emit(other) error = %v", err)
	}
	select {
	case callErr := <-done:
		t.Fatalf("Call() stopped on unrelated cancel signal: %v", callErr)
	case <-time.After(50 * time.Millisecond):
	}
	if err := eventBus.Emit(string(protocol.TopicToolCancel), protocol.ToolCancelPayload{Name: "blocking"}); err != nil {
		t.Fatalf("Emit(blocking) error = %v", err)
	}
	select {
	case callErr := <-done:
		if callErr == nil {
			t.Fatal("Call() error = nil, want canceled error")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Call() did not stop after cancel signal naming the running tool")
	}
}

// stuckTool ignores ctx, so only the detached tool goroutine lets the call
// cancel while it blocks. started closes on entry so tests cancel after the
// tool is actually running, never racing VM startup.
type stuckTool struct {
	started chan struct{}
	release chan struct{}
}

func (s *stuckTool) Definition() tools.FunctionDefinition {
	return tools.FunctionDefinition{Name: "stuck", Returns: protocol.String()}
}

func (s *stuckTool) Call(context.Context, json.RawMessage) (any, error) {
	close(s.started)
	<-s.release
	return "late", nil
}

func TestShouldCancelCallWhenToolIgnoresContext(t *testing.T) {
	stuck := &stuckTool{started: make(chan struct{}), release: make(chan struct{})}
	options := DefaultOptions()
	tool := NewCodemodeTool(&options, nil, stuck)
	t.Cleanup(tool.Close)
	t.Cleanup(func() { close(stuck.release) })

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, callErr := tool.Call(ctx, json.RawMessage("{\"code\":\"await stuck()\",\"status\":\"s\"}"))
		done <- callErr
	}()
	select {
	case <-stuck.started:
	case <-time.After(2 * time.Second):
		t.Fatal("tool never started")
	}
	cancel()
	select {
	case callErr := <-done:
		if !errors.Is(callErr, context.Canceled) {
			t.Fatalf("Call() error = %v, want context.Canceled; a canceled select arm that reports nil fails here", callErr)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Call() did not return after cancel while the tool ignored its context; dropping the ctx.Done select arm fails here")
	}
}

func TestShouldDropRuntimeWhenToolCallCanceled(t *testing.T) {
	stuck := &stuckTool{started: make(chan struct{}), release: make(chan struct{})}
	options := DefaultOptions()
	tool := NewCodemodeTool(&options, nil, stuck)
	t.Cleanup(tool.Close)
	t.Cleanup(func() { close(stuck.release) })

	if _, err := callCodemode(t, tool, context.Background(), "var kept = 1", 0); err != nil {
		t.Fatalf("seed Call() error = %v", err)
	}
	first := tool.currentRuntime()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, callErr := tool.Call(ctx, json.RawMessage("{\"code\":\"await stuck()\",\"status\":\"s\"}"))
		done <- callErr
	}()
	select {
	case <-stuck.started:
	case <-time.After(2 * time.Second):
		t.Fatal("tool never started")
	}
	cancel()
	if err := <-done; err != nil && !errors.Is(err, context.Canceled) {
		t.Fatalf("Call() error = %v, want context.Canceled", err)
	}
	if tool.currentRuntime() == first {
		t.Fatal("tool.currentRuntime() kept after cancel during a tool call, want it dropped")
	}
	got, err := callCodemode(t, tool, context.Background(), "typeof kept", 0)
	if err != nil || got != "undefined" {
		t.Fatalf("Call() after cancel = %q err=%v, want fresh VM without kept; keeping the canceled runtime fails here", got, err)
	}
}

func TestShouldRunOptionMiddlewareWhenCodemodeCallsTool(t *testing.T) {
	seen := make(chan string, 1)
	middleware := NewToolMiddleware(ToolHooks{
		Before: func(ctx context.Context, call *ToolCall) (context.Context, error) {
			seen <- call.Name
			return ctx, nil
		},
	})
	options := DefaultOptions()
	options.Middleware = middleware
	tool := NewCodemodeTool(&options, nil, echoTool{})
	t.Cleanup(tool.Close)

	if _, err := callCodemode(t, tool, context.Background(), "await echo(\"hi\")", 0); err != nil {
		t.Fatalf("Call() error = %v", err)
	}
	select {
	case name := <-seen:
		if name != "echo" {
			t.Errorf("Before hook name = %q, want echo", name)
		}
	default:
		t.Error("Before hook from Options.Middleware did not run")
	}
}

func TestShouldSkipNilBeforeHookWhenRunningMiddleware(t *testing.T) {
	middleware := NewToolMiddleware(ToolHooks{})
	invoked := false

	err := middleware.Run(context.Background(), &ToolCall{Name: "demo"}, func(context.Context) error {
		invoked = true
		return nil
	})
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if !invoked {
		t.Error("invoke did not run when hooks carried only nil callbacks")
	}
}

func TestShouldRunInvokeWhenMiddlewareIsNil(t *testing.T) {
	var middleware *ToolMiddleware
	invoked := false
	middleware.Use(ToolHooks{})

	err := middleware.Run(context.Background(), &ToolCall{Name: "demo"}, func(context.Context) error {
		invoked = true
		return nil
	})
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if !invoked {
		t.Error("invoke did not run with nil middleware")
	}
}

func TestShouldNotPanicWhenEventHooksHaveNilBus(t *testing.T) {
	middleware := NewToolMiddleware(ToolEventHooks(nil))

	err := middleware.Run(context.Background(), &ToolCall{Name: "demo"}, func(context.Context) error { return nil })
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
}

func TestShouldRejectToolWhenDefinitionNameEmpty(t *testing.T) {
	tool := NewCodemodeTool(mustDefaultOptions(), nil, namelessTool{})
	t.Cleanup(tool.Close)

	if _, err := callCodemode(t, tool, context.Background(), "1", 0); !errors.Is(err, ErrInvalidTool) {
		t.Fatalf("Call() error = %v, want ErrInvalidTool", err)
	}
}

func TestShouldRejectPromiseWhenArgumentCannotBeStringified(t *testing.T) {
	tool := NewCodemodeTool(mustDefaultOptions(), nil, echoTool{})
	t.Cleanup(tool.Close)

	_, err := callCodemode(t, tool, context.Background(), "const a = {}; a.self = a; await echo(a)", 0)
	if err == nil {
		t.Fatal("Call() error = nil, want argument encoding error")
	}
}

func TestShouldRejectPromiseWhenToolResultCannotBeConverted(t *testing.T) {
	tool := NewCodemodeTool(mustDefaultOptions(), nil, unsafePointerTool{})
	t.Cleanup(tool.Close)

	_, err := callCodemode(t, tool, context.Background(), "await unsafe_value()", 0)
	if err == nil {
		t.Fatal("Call() error = nil, want result conversion error")
	}
}

func TestShouldResolveUndefinedWhenToolReturnsNil(t *testing.T) {
	tool := NewCodemodeTool(mustDefaultOptions(), nil, nilResultTool{})
	t.Cleanup(tool.Close)

	got, err := callCodemode(t, tool, context.Background(), "(await nothing()) === undefined", 0)
	if err != nil {
		t.Fatalf("Call() error = %v", err)
	}
	if got != "true" {
		t.Errorf("Call() = %q, want true", got)
	}
}

func TestShouldConvertProxyWhenToolReturnsProxyPointer(t *testing.T) {
	tool := NewCodemodeTool(mustDefaultOptions(), nil, pointerProxyTool{})
	t.Cleanup(tool.Close)

	got, err := callCodemode(t, tool, context.Background(), "(await make_pointer_proxy()) instanceof QJS_PROXY_VALUE", 0)
	if err != nil {
		t.Fatalf("Call() error = %v", err)
	}
	if got != "true" {
		t.Errorf("Call() = %q, want true", got)
	}
}

func TestShouldResolveUndefinedWhenToolReturnsNilProxyPointer(t *testing.T) {
	tool := NewCodemodeTool(mustDefaultOptions(), nil, nilPointerProxyTool{})
	t.Cleanup(tool.Close)

	got, err := callCodemode(t, tool, context.Background(), "(await make_nil_proxy()) === undefined", 0)
	if err != nil {
		t.Fatalf("Call() error = %v", err)
	}
	if got != "true" {
		t.Errorf("Call() = %q, want true", got)
	}
}

func TestShouldSkipUndefinedArgumentWhenInvokingOpcode(t *testing.T) {
	tool := NewCodemodeTool(mustDefaultOptions(), nil, concatTool{})
	t.Cleanup(tool.Close)

	got, err := callCodemode(t, tool, context.Background(), "await concat(\"a\", undefined)", 0)
	if err != nil {
		t.Fatalf("Call() error = %v", err)
	}
	if got != "a" {
		t.Errorf("Call() = %q, want a", got)
	}
}

func mustDefaultOptions() *Options {
	options := DefaultOptions()
	return &options
}
