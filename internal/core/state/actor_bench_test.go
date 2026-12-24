package state

import (
	"context"
	"errors"
	"runtime"
	"testing"
)

func BenchmarkSend(b *testing.B) {
	actor := newCounter(b, 0, 4096)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = actor.Run(context.Background())
	}()
	b.ReportAllocs()
	for b.Loop() {
		if err := actor.Send(message{Delta: 1}); err != nil {
			b.Fatalf("Send error: %v", err)
		}
	}
	b.StopTimer()
	actor.Close()
	<-done
}

func BenchmarkSendParallel(b *testing.B) {
	actor := newCounter(b, 0, 4096)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = actor.Run(context.Background())
	}()
	b.ReportAllocs()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			if err := actor.Send(message{Delta: 1}); errors.Is(err, ErrFull) {
				runtime.Gosched()
				continue
			} else if err != nil {
				b.Errorf("Send error: %v", err)
			}
		}
	})
	b.StopTimer()
	actor.Close()
	<-done
}

func BenchmarkRead(b *testing.B) {
	actor := newCounter(b, 0, 64)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = actor.Run(context.Background())
	}()
	req := NewReadReq(func(*int) {})
	b.ReportAllocs()
	for b.Loop() {
		if err := actor.Read(req); err != nil {
			b.Fatalf("Read error: %v", err)
		}
	}
	b.StopTimer()
	actor.Close()
	<-done
}

// BenchmarkReadAfterSend measures one Send followed by one Read: the pattern
// every controller uses to observe state it just changed. A Read that sees a
// stale state pays an extra owner wake-up, which this benchmark makes visible.
func BenchmarkReadAfterSend(b *testing.B) {
	actor := newCounter(b, 0, 64)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = actor.Run(context.Background())
	}()
	got := 0
	req := NewReadReq(func(s *int) { got = *s })
	b.ReportAllocs()
	for b.Loop() {
		if err := actor.Send(message{Delta: 1}); err != nil {
			b.Fatalf("Send error: %v", err)
		}
		if err := actor.Read(req); err != nil {
			b.Fatalf("Read error: %v", err)
		}
		_ = got
	}
	b.StopTimer()
	actor.Close()
	<-done
}

func BenchmarkRoundTrip(b *testing.B) {
	actor := newCounter(b, 0, 64)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = actor.Run(context.Background())
	}()
	sum := 0
	req := NewReadReq(func(s *int) { sum = *s })
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		if err := actor.Send(message{Delta: 1}); err != nil {
			b.Fatalf("Send error: %v", err)
		}
		if err := actor.Read(req); err != nil {
			b.Fatalf("Read error: %v", err)
		}
		_ = sum
	}
	b.StopTimer()
	actor.Close()
	<-done
}
