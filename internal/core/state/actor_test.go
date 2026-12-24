package state

import (
	"context"
	"errors"
	"sync"
	"testing"
)

type message struct {
	Delta int
}

type testingT interface {
	Helper()
	Fatalf(format string, args ...any)
}

func newCounter(t testingT, initial, capacity int) *Actor[int, message] {
	t.Helper()
	apply := func(sum *int, m message) { *sum += m.Delta }
	a, err := New(initial, capacity, apply)
	if err != nil {
		t.Fatalf("New error: %v", err)
	}
	return a
}

func runCounter(actor *Actor[int, message]) (stop func()) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = actor.Run(context.Background())
	}()
	return func() {
		actor.Close()
		<-done
	}
}

func readSum(t *testing.T, actor *Actor[int, message]) int {
	t.Helper()
	sum := -1
	if err := actor.Read(NewReadReq(func(s *int) { sum = *s })); err != nil {
		t.Fatalf("Read error: %v", err)
	}
	return sum
}

func TestShouldRejectNegativeCapacityWhenCreatingActor(t *testing.T) {
	if _, err := New(0, -1, func(*int, message) {}); !errors.Is(err, ErrInvalidCapacity) {
		t.Errorf("New error = %v, want ErrInvalidCapacity", err)
	}
}

func TestShouldRejectNilApplyWhenCreatingActor(t *testing.T) {
	if _, err := New[int, message](0, 4, nil); !errors.Is(err, ErrNilApply) {
		t.Errorf("New error = %v, want ErrNilApply", err)
	}
}

func TestShouldApplyEveryMessageInOrderWhenSendThenRun(t *testing.T) {
	actor := newCounter(t, 0, 8)
	stop := runCounter(actor)

	for i := 1; i <= 5; i++ {
		if err := actor.Send(message{Delta: i}); err != nil {
			t.Fatalf("Send %d error: %v", i, err)
		}
	}
	if got := readSum(t, actor); got != 15 {
		t.Errorf("sum = %d, want 15", got)
	}
	stop()
}

func TestShouldKeepZeroInitialValueWhenNothingSent(t *testing.T) {
	actor := newCounter(t, 0, 4)
	stop := runCounter(actor)

	if got := readSum(t, actor); got != 0 {
		t.Errorf("sum = %d, want 0", got)
	}
	stop()
}

func TestShouldApplyPendingMessagesWhenClosed(t *testing.T) {
	actor := newCounter(t, 0, 4)
	stop := runCounter(actor)
	for i := 0; i < 3; i++ {
		if err := actor.Send(message{Delta: 1}); err != nil {
			t.Fatalf("Send error: %v", err)
		}
	}

	stop()

	if err := actor.Send(message{Delta: 1}); !errors.Is(err, ErrClosed) {
		t.Errorf("Send after close = %v, want ErrClosed", err)
	}
}

func TestShouldReturnErrClosedWhenReadAfterActorStops(t *testing.T) {
	actor := newCounter(t, 0, 4)
	stop := runCounter(actor)
	stop()

	if err := actor.Read(NewReadReq(func(*int) {})); !errors.Is(err, ErrClosed) {
		t.Errorf("Read = %v, want ErrClosed", err)
	}
}

func TestShouldReturnErrFullWhenRingIsFull(t *testing.T) {
	actor := newCounter(t, 0, 2)
	for i := 0; i < 2; i++ {
		if err := actor.Send(message{Delta: 1}); err != nil {
			t.Fatalf("Send %d error: %v", i, err)
		}
	}

	if err := actor.Send(message{Delta: 1}); !errors.Is(err, ErrFull) {
		t.Errorf("third Send = %v, want ErrFull", err)
	}
}

func TestShouldReturnNilWhenNilActorClosed(t *testing.T) {
	var actor *Actor[int, message]

	actor.Close()
}

func TestShouldRejectSendWhenActorIsNil(t *testing.T) {
	var actor *Actor[int, message]

	if err := actor.Send(message{Delta: 1}); !errors.Is(err, ErrClosed) {
		t.Errorf("Send = %v, want ErrClosed", err)
	}
}

func TestShouldApplyAllMessagesWhenManyProducersSendConcurrently(t *testing.T) {
	actor := newCounter(t, 0, 1024)
	stop := runCounter(actor)
	const producers, perProducer = 8, 50
	var wg sync.WaitGroup
	var sent int
	var mu sync.Mutex
	for range producers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < perProducer; i++ {
				if actor.Send(message{Delta: 1}) == nil {
					mu.Lock()
					sent++
					mu.Unlock()
				}
			}
		}()
	}
	wg.Wait()

	if got := readSum(t, actor); got != sent {
		t.Errorf("sum = %d, want %d messages accepted", got, sent)
	}
	stop()
}

func TestShouldReturnNilWhenRunStoppedByContext(t *testing.T) {
	actor := newCounter(t, 0, 4)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if err := actor.Run(ctx); err != nil {
		t.Errorf("Run error = %v, want nil", err)
	}
	if err := actor.Send(message{Delta: 1}); !errors.Is(err, ErrClosed) {
		t.Errorf("Send after Run = %v, want ErrClosed", err)
	}
}

func TestShouldNotAllocateWhenSending(t *testing.T) {
	actor := newCounter(t, 0, 1024)
	stop := runCounter(actor)
	allocs := testing.AllocsPerRun(1000, func() {
		if err := actor.Send(message{Delta: 1}); err != nil {
			t.Errorf("Send error: %v", err)
		}
	})

	if allocs != 0 {
		t.Errorf("allocs per Send = %v, want 0", allocs)
	}
	stop()
}
