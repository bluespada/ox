//go:build leakdiag

// Package runtime leak diagnostics for the reused VM and per-turn lifecycle.
// Run: go test -tags leakdiag -run TestLeak -v ./internal/runtime/
//
// Each test asserts one leak-free contract. A failure names the observable
// that grew, so the suite doubles as the diagnosis.
package runtime

import (
	"context"
	"encoding/json"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bluespada/ox/internal/core/bus"
	schemaruntime "github.com/bluespada/ox/internal/schema/runtime"
	schematools "github.com/bluespada/ox/internal/schema/tools"
)

func leakCall(t *testing.T, tool *CodemodeTool, ctx context.Context, code string, timeoutMs int) string {
	t.Helper()
	payload := map[string]any{"code": code, "status": "s"}
	if timeoutMs > 0 {
		payload["timeoutMs"] = timeoutMs
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("Marshal() error = %v", err)
	}
	got, err := tool.Call(ctx, raw)
	if err != nil {
		t.Fatalf("Call() error = %v", err)
	}
	return got
}

func leakHeap() uint64 {
	var m runtime.MemStats
	runtime.GC()
	runtime.GC()
	runtime.ReadMemStats(&m)
	return m.HeapAlloc
}

// Contract: a completed Call in one turn must not leave Go heap growth behind.
func TestLeakShouldKeepHeapFlatAcrossRepeatedCalls(t *testing.T) {
	options := DefaultOptions()
	tool := NewCodemodeTool(&options, nil, echoTool{}, concatTool{}, objectTool{})
	t.Cleanup(tool.Close)
	leakCall(t, tool, context.Background(), "1", 0)

	base := leakHeap()
	for i := 0; i < 1000; i++ {
		leakCall(t, tool, context.Background(), "1", 0)
	}
	after := leakHeap()
	growth := int64(after) - int64(base)
	t.Logf("heap growth over 1000 no-op calls = %d bytes (%d/call)", growth, growth/1000)
	if growth > 4096 {
		t.Errorf("heap grew %d bytes over 1000 no-op calls in one turn, want under 4KB (previously ~3.7MB)", growth)
	}
}

// Contract: a tool function saved in one call must stay the same global in
// the next call of the reused VM.
func TestLeakShouldKeepOpcodeIdentityAcrossCalls(t *testing.T) {
	options := DefaultOptions()
	tool := NewCodemodeTool(&options, nil, echoTool{})
	t.Cleanup(tool.Close)
	leakCall(t, tool, context.Background(), "globalThis.saved = echo; 1", 0)

	got := leakCall(t, tool, context.Background(), "echo === saved", 0)
	if got != "true" {
		t.Errorf("echo === saved = %q, want true", got)
	}
}

// Contract: passing arguments to a tool must not grow wasm linear memory.
func TestLeakShouldNotGrowWASMMemoryWhenToolArgumentsPassed(t *testing.T) {
	options := DefaultOptions()
	tool := NewCodemodeTool(&options, nil, echoTool{})
	t.Cleanup(tool.Close)
	leakCall(t, tool, context.Background(), "await echo('warm')", 0)

	start := tool.currentRuntime().rt.Mem().Size()
	for i := 0; i < 40; i++ {
		leakCall(t, tool, context.Background(), "(await echo('x'.repeat(50000))).length", 0)
	}
	end := tool.currentRuntime().rt.Mem().Size()
	t.Logf("wasm memory %d -> %d after 40 calls with 50KB args", start, end)
	if end != start {
		t.Errorf("wasm memory grew %d bytes over 40 tool argument deliveries, want 0", end-start)
	}
}

// Contract: closing a CodemodeTool releases its bus subscription and goroutine.
func TestLeakShouldReleaseBusHandlerWhenCodemodeToolClosed(t *testing.T) {
	eventBus, err := bus.New(bus.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = eventBus.Shutdown(context.Background()) })
	options := DefaultOptions()
	wireBus(&options, eventBus)
	before := runtime.NumGoroutine()
	for i := 0; i < 20; i++ {
		tool := NewCodemodeTool(&options, nil)
		tool.Close()
	}
	time.Sleep(20 * time.Millisecond)
	after := runtime.NumGoroutine()
	t.Logf("goroutines %d -> %d after 20 closed turns", before, after)
	if after != before {
		t.Errorf("goroutines grew by %d after 20 closed turns, want 0", after-before)
	}
}

// Contract: a completed timed call must release its timeout context, even when
// the caller's context is cancelable.
func TestLeakShouldReleaseTimeoutContextWhenTimedCallReturns(t *testing.T) {
	parent, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	options := DefaultOptions()
	tool := NewCodemodeTool(&options, nil)
	t.Cleanup(tool.Close)
	leakCall(t, tool, parent, "1", 60_000)

	base := leakHeap()
	for i := 0; i < 1000; i++ {
		leakCall(t, tool, parent, "1", 60_000)
	}
	after := leakHeap()
	growth := int64(after) - int64(base)
	t.Logf("heap growth over 1000 timed calls = %d bytes (%d/call)", growth, growth/1000)
	if growth > 4096 {
		t.Errorf("heap grew %d bytes over 1000 timed calls, want under 4KB (WithCancel cancel must not be overwritten)", growth)
	}
	before := runtime.NumGoroutine()
	for i := 0; i < 50; i++ {
		leakCall(t, tool, parent, "1", 60_000)
	}
	time.Sleep(20 * time.Millisecond)
	if after := runtime.NumGoroutine(); after != before {
		t.Errorf("goroutines %d -> %d after 50 completed timed calls, want unchanged", before, after)
	}
}

// Contract: a new CodemodeTool per turn must not retain the previous tool
// through the shared bus once that tool is closed.
func TestLeakShouldReleaseClosedTurnToolWhenBusShared(t *testing.T) {
	eventBus, err := bus.New(bus.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = eventBus.Shutdown(context.Background()) })
	options := DefaultOptions()
	wireBus(&options, eventBus)
	collected := make(chan struct{}, 20)
	for i := 0; i < 20; i++ {
		tool := NewCodemodeTool(&options, nil)
		runtime.SetFinalizer(tool, func(*CodemodeTool) { collected <- struct{}{} })
		leakCall(t, tool, context.Background(), "1", 0)
		tool.Close()
	}
	for i := 0; i < 5; i++ {
		runtime.GC()
	}
	got := 0
	for {
		select {
		case <-collected:
			got++
		default:
			goto done
		}
	}
done:
	t.Logf("closed turn tools collected = %d/20", got)
	if got != 20 {
		t.Errorf("collected %d of 20 closed turn tools, want 20 (bus handler retains the tool)", got)
	}
}

var leakProxyCollected atomic.Uint64

type leakProxyTool struct{}

func (leakProxyTool) Definition() schematools.Tool {
	return schematools.Tool{Name: "make_leak_proxy", Returns: schemaruntime.Proxy()}
}

func (leakProxyTool) Call(context.Context, json.RawMessage) (any, error) {
	value := &struct{ Name string }{Name: "opaque"}
	runtime.SetFinalizer(value, func(*struct{ Name string }) { leakProxyCollected.Add(1) })
	return schemaruntime.ProxyValue{Value: value}, nil
}

// Contract: a ProxyValue returned to JavaScript must stay reachable for the
// turn (JS may keep it in a top-level variable across calls) and be released
// when the turn's runtime closes.
func TestLeakShouldReleaseProxyValuesWhenRuntimeCloses(t *testing.T) {
	options := DefaultOptions()
	tool := NewCodemodeTool(&options, nil, leakProxyTool{})
	for i := 0; i < 20; i++ {
		leakCall(t, tool, context.Background(), "await make_leak_proxy()", 0)
	}
	for i := 0; i < 5; i++ {
		runtime.GC()
	}
	beforeClose := leakProxyCollected.Load()
	tool.Close()
	for i := 0; i < 5; i++ {
		runtime.GC()
	}
	afterClose := leakProxyCollected.Load()
	t.Logf("proxy Go values collected before Close = %d/20, after Close = %d/20", beforeClose, afterClose)
	if beforeClose != 0 {
		t.Errorf("collected %d of 20 proxy values while runtime open, want 0 (JS may still hold them)", beforeClose)
	}
	if afterClose != 20 {
		t.Errorf("collected %d of 20 proxy values after runtime Close, want 20", afterClose)
	}
}

// Contract: each turn's CodemodeTool and VM must be released once the turn
// closes, even without a bus.
func TestLeakShouldReleaseClosedTurnWithoutBus(t *testing.T) {
	options := DefaultOptions()
	collected := make(chan struct{}, 20)
	for i := 0; i < 20; i++ {
		tool := NewCodemodeTool(&options, nil)
		runtime.SetFinalizer(tool, func(*CodemodeTool) { collected <- struct{}{} })
		leakCall(t, tool, context.Background(), "1", 0)
		tool.Close()
	}
	for i := 0; i < 5; i++ {
		runtime.GC()
	}
	got := 0
	for {
		select {
		case <-collected:
			got++
		default:
			goto done
		}
	}
done:
	if got != 20 {
		t.Errorf("collected %d of 20 closed turn tools without a bus, want 20", got)
	}
}
