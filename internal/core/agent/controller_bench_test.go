package agent

import (
	"context"
	"testing"
)

func BenchmarkControllerSubmitFlush(b *testing.B) {
	c := NewController(&ControllerOptions{
		Context: context.Background(),
		Turn:    func(context.Context, string, Hooks) error { return nil },
	})
	b.Cleanup(c.Close)
	b.ReportAllocs()
	for b.Loop() {
		c.Submit("hello")
		_, _ = c.Flush()
	}
}

func BenchmarkControllerSubmitParallel(b *testing.B) {
	c := NewController(&ControllerOptions{
		Context: context.Background(),
		Turn:    func(context.Context, string, Hooks) error { return nil },
	})
	b.Cleanup(c.Close)
	b.ReportAllocs()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			c.Submit("hello")
			_ = c.Busy()
		}
	})
}

func BenchmarkApplyTurnEnd(b *testing.B) {
	s := newIdleState()
	s.Status = StatusBusy
	b.ReportAllocs()
	for b.Loop() {
		_ = Apply(&s, EnqueueMsg{Text: "next", Mode: ModeFollowUp})
		_ = Apply(&s, TurnEndMsg{})
	}
}
