package bus

import (
	"context"
	"runtime"
	"testing"
	"time"
)

func TestShouldStopDeliveringWhenSubscriptionRemoved(t *testing.T) {
	b := mustNew(t, Options{})
	t.Cleanup(func() { mustShutdown(t, b) })
	got := make(chan int, 2)
	remove, err := b.Subscribe[int]("k", func(_ context.Context, value int) { got <- value })
	if err != nil {
		t.Fatalf("Subscribe() error = %v", err)
	}

	mustEmit(t, b, "k", 1)
	if value := <-got; value != 1 {
		t.Errorf("handler received %d, want 1 before removal", value)
	}
	remove()
	remove()
	mustEmit(t, b, "k", 2)
	select {
	case value := <-got:
		t.Errorf("handler received %d after remove, want nothing", value)
	default:
	}
}

func TestShouldKeepOtherSubscriptionsWhenOneRemoved(t *testing.T) {
	b := mustNew(t, Options{})
	t.Cleanup(func() { mustShutdown(t, b) })
	kept := make(chan int, 1)
	remove, err := b.Subscribe[int]("k", func(context.Context, int) {})
	if err != nil {
		t.Fatalf("Subscribe() error = %v", err)
	}
	mustOn[int](t, b, "k", func(_ context.Context, value int) { kept <- value })

	remove()
	mustEmit(t, b, "k", 7)

	if got := <-kept; got != 7 {
		t.Errorf("kept handler received %d, want 7", got)
	}
}

func TestShouldReleaseHandlerGoroutineWhenSubscriptionRemoved(t *testing.T) {
	b := mustNew(t, Options{})
	t.Cleanup(func() { mustShutdown(t, b) })
	before := goroutineCount()
	remove, err := b.Subscribe[int]("k", func(context.Context, int) {})
	if err != nil {
		t.Fatalf("Subscribe() error = %v", err)
	}
	remove()

	// The handler goroutine closes sub.removed on its way out; the runtime may
	// still count it for a moment after remove returns. Poll briefly so a real
	// leak still fails while the goroutine's own exit is not a race.
	deadline := time.Now().Add(2 * time.Second)
	for goroutineCount() != before && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if after := goroutineCount(); after != before {
		t.Errorf("goroutines = %d after remove, want %d", after, before)
	}
}

func goroutineCount() int { return runtime.NumGoroutine() }
