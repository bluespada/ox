package runtime

import (
	"context"
	"runtime"
	"testing"

	"github.com/bluespada/ox/internal/core/bus"
)

func leakMetrics(tool *CodemodeTool) (heap uint64, vm uint32) {
	runtime.GC()
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m.HeapAlloc, tool.currentRuntime().rt.Mem().Size()
}

func callNoopB(b *testing.B, tool *CodemodeTool, n int) {
	b.Helper()
	raw := []byte(`{"code":"1","status":"s"}`)
	for i := 0; i < n; i++ {
		if _, err := tool.Call(context.Background(), raw); err != nil {
			b.Fatalf("Call() error = %v", err)
		}
	}
}

func reportLeakGrowth(b *testing.B, tool *CodemodeTool) {
	b.Helper()
	const half = 1000
	callNoopB(b, tool, 10)
	heap0, wasm0 := leakMetrics(tool)
	callNoopB(b, tool, half)
	heap1, wasm1 := leakMetrics(tool)
	callNoopB(b, tool, half)
	heap2, wasm2 := leakMetrics(tool)
	b.ReportMetric(float64(int64(heap1)-int64(heap0))/half, "heapB/first1000")
	b.ReportMetric(float64(int64(heap2)-int64(heap1))/half, "heapB/second1000")
	b.ReportMetric(float64(int64(wasm1)-int64(wasm0)), "wasmB/first1000")
	b.ReportMetric(float64(int64(wasm2)-int64(wasm1)), "wasmB/second1000")
}

// BenchmarkCodemodeLeakGrowth reports the heap and wasm memory delta of two
// back-to-back 1000-call halves. A leak shows as a positive second-half delta;
// a leak-free reused VM reports no growth.
func BenchmarkCodemodeLeakGrowth(b *testing.B) {
	options := DefaultOptions()
	tool := NewCodemodeTool(&options, nil, echoTool{})
	defer tool.Close()
	reportLeakGrowth(b, tool)
}

// BenchmarkCodemodeLeakGrowthWithTools repeats the growth probe with three
// bound tools so bindTools re-registers every opcode on each call.
func BenchmarkCodemodeLeakGrowthWithTools(b *testing.B) {
	options := DefaultOptions()
	tool := NewCodemodeTool(&options, nil, echoTool{}, concatTool{}, objectTool{})
	defer tool.Close()
	reportLeakGrowth(b, tool)
}

// BenchmarkTurnToolLeakGrowth creates and closes 100 turn tools twice against
// one shared bus and reports goroutine and heap deltas. A turn whose handler is
// never released shows a positive second-half delta.
func BenchmarkTurnToolLeakGrowth(b *testing.B) {
	eventBus, err := bus.New(bus.Options{})
	if err != nil {
		b.Fatal(err)
	}
	defer func() { _ = eventBus.Shutdown(context.Background()) }()
	options := DefaultOptions()
	wireBus(&options, eventBus)

	run := func(n int) {
		for i := 0; i < n; i++ {
			tool := NewCodemodeTool(&options, nil)
			tool.Close()
		}
	}
	run(10)
	g0, h0 := runtime.NumGoroutine(), benchHeap()
	run(100)
	g1, h1 := runtime.NumGoroutine(), benchHeap()
	run(100)
	g2, h2 := runtime.NumGoroutine(), benchHeap()

	b.ReportMetric(float64(g1-g0)/100, "goroutine/firstTurn")
	b.ReportMetric(float64(g2-g1)/100, "goroutine/secondTurn")
	b.ReportMetric(float64(int64(h1)-int64(h0))/100, "heapB/firstTurn")
	b.ReportMetric(float64(int64(h2)-int64(h1))/100, "heapB/secondTurn")
	b.ReportMetric(0, "ns/op")
}

func benchHeap() uint64 {
	runtime.GC()
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m.HeapAlloc
}
