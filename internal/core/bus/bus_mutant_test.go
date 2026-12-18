package bus

import (
	"context"
	"errors"
	"testing"
)

func TestShouldKeepDroppedZeroWhenQueueReachesCapacityExactly(t *testing.T) {
	b := mustNew(t, Options{Capacity: 1})
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	mustOn[int](t, b, "k", func(_ context.Context, value int) {
		started <- struct{}{}
		<-release
	})

	mustEmit(t, b, "k", 1)
	<-started
	mustEmit(t, b, "k", 2)
	if got := b.Dropped(); got != 0 {
		t.Errorf("Dropped after second emit = %d, want 0", got)
	}
	close(release)
	mustShutdown(t, b)
}

func TestShouldKeepFastHandlerReceivingWhenSlowHandlerQueueIsFull(t *testing.T) {
	b := mustNew(t, Options{Capacity: 1})
	slowStarted := make(chan struct{}, 1)
	slowRelease := make(chan struct{})
	fast := make(chan int, 8)
	mustOn[int](t, b, "k", func(context.Context, int) {
		slowStarted <- struct{}{}
		<-slowRelease
	})
	mustOn[int](t, b, "k", func(_ context.Context, value int) { fast <- value })

	mustEmit(t, b, "k", 1)
	<-slowStarted
	mustEmit(t, b, "k", 2)
	mustEmit(t, b, "k", 3)

	if got := <-fast; got != 1 {
		t.Errorf("fast first value = %d, want 1", got)
	}
	if got := <-fast; got != 2 {
		t.Errorf("fast second value = %d, want 2", got)
	}
	if got := <-fast; got != 3 {
		t.Errorf("fast third value = %d, want 3", got)
	}
	if got := b.Dropped(); got != 1 {
		t.Errorf("Dropped = %d, want 1 (one drop for the slow queue)", got)
	}
	close(slowRelease)
	mustShutdown(t, b)
}

func TestShouldDeliverOnlyToHandlersRegisteredBeforeEmit(t *testing.T) {
	b := mustNew(t, Options{})
	early := make(chan int, 2)
	late := make(chan int, 2)
	mustOn[int](t, b, "k", func(_ context.Context, value int) { early <- value })
	mustEmit(t, b, "k", 1)

	mustOn[int](t, b, "k", func(_ context.Context, value int) { late <- value })
	mustEmit(t, b, "k", 2)

	if got := <-early; got != 1 {
		t.Errorf("early first value = %d, want 1", got)
	}
	if got := <-early; got != 2 {
		t.Errorf("early second value = %d, want 2", got)
	}
	if got := <-late; got != 2 {
		t.Errorf("late first value = %d, want 2", got)
	}
	select {
	case got := <-late:
		t.Errorf("late handler received stale %d, want nothing", got)
	default:
	}
	mustShutdown(t, b)
}

func TestShouldKeepExistingHandlerWhenLaterOnHasTypeMismatch(t *testing.T) {
	b := mustNew(t, Options{})
	out := make(chan int, 1)
	mustOn[int](t, b, "k", func(_ context.Context, value int) { out <- value })

	if err := b.On[string]("k", func(context.Context, string) {}); !errors.Is(err, ErrTypeMismatch) {
		t.Errorf("On error = %v, want ErrTypeMismatch", err)
	}
	mustEmit(t, b, "k", 5)
	if got := <-out; got != 5 {
		t.Errorf("handler value = %d, want 5", got)
	}
	mustShutdown(t, b)
}
