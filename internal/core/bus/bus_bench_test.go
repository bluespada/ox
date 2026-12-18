package bus

import (
	"context"
	"sync/atomic"
	"testing"
)

func BenchmarkEmitUnknownKey(b *testing.B) {
	bus, err := New(Options{})
	if err != nil {
		b.Fatalf("New error: %v", err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := bus.Emit[int]("missing", i); err != nil {
			b.Fatalf("Emit error: %v", err)
		}
	}
	b.StopTimer()
	_ = bus.Shutdown(context.Background())
}

func BenchmarkEmitOneHandler(b *testing.B) {
	bus, err := New(Options{Capacity: 4096})
	if err != nil {
		b.Fatalf("New error: %v", err)
	}
	var sink atomic.Int64
	if err := bus.On[int]("k", func(context.Context, int) { sink.Add(1) }); err != nil {
		b.Fatalf("On error: %v", err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := bus.Emit[int]("k", i); err != nil {
			b.Fatalf("Emit error: %v", err)
		}
	}
	b.StopTimer()
	_ = bus.Shutdown(context.Background())
}

func BenchmarkParallelEmitOneHandler(b *testing.B) {
	bus, err := New(Options{Capacity: 4096})
	if err != nil {
		b.Fatalf("New error: %v", err)
	}
	var sink atomic.Int64
	if err := bus.On[int]("k", func(context.Context, int) { sink.Add(1) }); err != nil {
		b.Fatalf("On error: %v", err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			if err := bus.Emit[int]("k", 1); err != nil {
				b.Errorf("Emit error: %v", err)
			}
		}
	})
	b.StopTimer()
	_ = bus.Shutdown(context.Background())
}

func BenchmarkParallelEmitThreeHandlers(b *testing.B) {
	bus, err := New(Options{Capacity: 4096})
	if err != nil {
		b.Fatalf("New error: %v", err)
	}
	var sink atomic.Int64
	for range 3 {
		if err := bus.On[int]("k", func(context.Context, int) { sink.Add(1) }); err != nil {
			b.Fatalf("On error: %v", err)
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			if err := bus.Emit[int]("k", 1); err != nil {
				b.Errorf("Emit error: %v", err)
			}
		}
	})
	b.StopTimer()
	_ = bus.Shutdown(context.Background())
}
