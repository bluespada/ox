package runtime

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

func benchCall(b *testing.B, tool *CodemodeTool, raw []byte) {
	b.Helper()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := tool.Call(context.Background(), raw); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkCodemodeNoopCall measures one Call in the reused VM. The B/op and
// allocs/op trend across -benchtime and the reported growth show whether a
// call leaves memory behind; bindTools runs on every Call.
func BenchmarkCodemodeNoopCall(b *testing.B) {
	options := DefaultOptions()
	tool := NewCodemodeTool(&options, nil)
	defer tool.Close()
	raw, _ := json.Marshal(map[string]any{"code": "1", "status": "s"})
	benchCall(b, tool, raw)
}

// BenchmarkCodemodeToolCall measures a Call that invokes one bound opcode with
// arguments, covering bindTools, argument conversion, and promise resolution.
func BenchmarkCodemodeToolCall(b *testing.B) {
	options := DefaultOptions()
	tool := NewCodemodeTool(&options, nil, echoTool{})
	defer tool.Close()
	raw, _ := json.Marshal(map[string]any{"code": "await echo('hi')", "status": "s"})
	benchCall(b, tool, raw)
}

// BenchmarkCodemodeLargeArgumentCall measures a Call passing a 50KB string to
// a bound opcode, covering this.Args() cloning and wasm memory growth.
func BenchmarkCodemodeLargeArgumentCall(b *testing.B) {
	options := DefaultOptions()
	tool := NewCodemodeTool(&options, nil, echoTool{})
	defer tool.Close()
	raw, _ := json.Marshal(map[string]any{"code": "(await echo('x'.repeat(50000))).length", "status": "s"})
	benchCall(b, tool, raw)
}

// BenchmarkCodemodeTimedCall measures a Call carrying timeoutMs=60000, which
// allocates an extra WithTimeout context on top of WithCancel.
func BenchmarkCodemodeTimedCall(b *testing.B) {
	options := DefaultOptions()
	tool := NewCodemodeTool(&options, nil)
	defer tool.Close()
	raw, _ := json.Marshal(map[string]any{"code": "1", "status": "s", "timeoutMs": 60_000})
	benchCall(b, tool, raw)
}

// BenchmarkBindTools measures re-binding every opcode into the VM, the work
// Call repeats on every call because the runtime is reused.
func BenchmarkBindTools(b *testing.B) {
	options := DefaultOptions()
	tool := NewCodemodeTool(&options, nil, echoTool{})
	defer tool.Close()
	if _, err := tool.Call(context.Background(), json.RawMessage(`{"code":"1","status":"s"}`)); err != nil {
		b.Fatal(err)
	}
	rt := tool.currentRuntime()
	callCtx := func() context.Context { return context.Background() }
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := rt.bindTools(callCtx, tool.registry, tool.middleware, tool.setCurrentTool, tool.activeBudget); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkRuntimeEval measures a bare Eval on one Runtime without opcode
// binding, isolating the VM evaluation cost from bindTools.
func BenchmarkRuntimeEval(b *testing.B) {
	rt, err := New(mustDefaultOptions())
	if err != nil {
		b.Fatal(err)
	}
	defer rt.Close()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := rt.Eval("bench.js", "1"); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkCodemodeFailingToolCall measures a Call whose bound tool returns
// an error, covering the goroutine spawn, outcome channel, and rejectPromise.
func BenchmarkCodemodeFailingToolCall(b *testing.B) {
	options := DefaultOptions()
	tool := NewCodemodeTool(&options, nil, failingTool{})
	defer tool.Close()
	raw, _ := json.Marshal(map[string]any{"code": "await failing()", "status": "s"})
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := tool.Call(context.Background(), raw); err == nil {
			b.Fatal("Call() error = nil, want tool error")
		}
	}
}

// BenchmarkCodemodeCanceledToolCall measures a Call that is canceled while a
// bound tool blocks, covering the select cancel arm and the runtime drop.
func BenchmarkCodemodeCanceledToolCall(b *testing.B) {
	options := DefaultOptions()
	blocking := &blockingTool{started: make(chan struct{})}
	tool := NewCodemodeTool(&options, nil, blocking)
	defer tool.Close()
	raw, _ := json.Marshal(map[string]any{"code": "await blocking()", "status": "s"})
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ctx, cancel := context.WithTimeout(context.Background(), time.Millisecond)
		if _, err := tool.Call(ctx, raw); err == nil {
			b.Fatal("Call() error = nil, want cancel")
		}
		cancel()
	}
}

// BenchmarkNewCodemodeTool measures building one turn's tool, which registers
// a bus handler and goroutine when Options.Bus is set.
func BenchmarkNewCodemodeTool(b *testing.B) {
	options := DefaultOptions()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		tool := NewCodemodeTool(&options, nil)
		tool.Close()
	}
}
