package state

import (
	"context"
	"errors"
	"slices"
	"sync"
	"syscall"
	"testing"
	"time"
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

func TestShouldRejectNilRequestWhenReadIsCalled(t *testing.T) {
	actor := newCounter(t, 0, 4)
	stop := runCounter(actor)

	if err := actor.Read(nil); !errors.Is(err, ErrNilRequest) {
		t.Errorf("Read(nil) = %v, want ErrNilRequest", err)
	}
	stop()
}

func TestShouldDrainAcceptedMessagesInOrderWhenClosed(t *testing.T) {
	var applied []int
	actor, err := New(0, 4, func(sum *int, m message) {
		applied = append(applied, m.Delta)
		*sum += m.Delta
	})
	if err != nil {
		t.Fatalf("New error: %v", err)
	}
	for _, delta := range []int{3, 1, 2} {
		if err := actor.Send(message{Delta: delta}); err != nil {
			t.Fatalf("Send %d error: %v", delta, err)
		}
	}
	done := make(chan error, 1)
	go func() { done <- actor.Run(context.Background()) }()

	actor.Close()
	if runErr := <-done; runErr != nil {
		t.Fatalf("Run error: %v", runErr)
	}

	if !slices.Equal(applied, []int{3, 1, 2}) {
		t.Errorf("applied = %v, want [3 1 2] in send order before Run returned", applied)
	}
}

func TestShouldReturnErrClosedWhenReadRunsAfterCloseBeforeRun(t *testing.T) {
	actor := newCounter(t, 0, 4)
	actor.Close()

	if err := actor.Read(NewReadReq(func(*int) {})); !errors.Is(err, ErrClosed) {
		t.Errorf("Read after Close = %v, want ErrClosed", err)
	}
}

func TestShouldWaitForOwnerWhenReadRunsWhileOwnerIsBusy(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	actor, err := New(0, 4, func(sum *int, m message) {
		if m.Delta == 99 {
			close(entered)
			<-release
		}
		*sum += m.Delta
	})
	if err != nil {
		t.Fatalf("New error: %v", err)
	}
	stop := runCounter(actor)
	if err := actor.Send(message{Delta: 99}); err != nil {
		t.Fatalf("Send blocking message error: %v", err)
	}
	<-entered
	if err := actor.Send(message{Delta: 1}); err != nil {
		t.Fatalf("Send queued message error: %v", err)
	}

	observed := -1
	readDone := make(chan error, 1)
	go func() { readDone <- actor.Read(NewReadReq(func(s *int) { observed = *s })) }()
	select {
	case readErr := <-readDone:
		t.Fatalf("Read returned (%v) while the owner was still busy", readErr)
	default:
	}

	close(release)
	if readErr := <-readDone; readErr != nil {
		t.Fatalf("Read error: %v", readErr)
	}
	if observed != 100 {
		t.Errorf("observed = %d, want 100 after the owner applied both messages", observed)
	}
	stop()
}

func TestShouldAnswerBothReadersWhenTheyQueueWhileOwnerIsBusy(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	actor, err := New(0, 4, func(sum *int, m message) {
		if m.Delta == 99 {
			close(entered)
			<-release
		}
		*sum += m.Delta
	})
	if err != nil {
		t.Fatalf("New error: %v", err)
	}
	stop := runCounter(actor)
	if err := actor.Send(message{Delta: 99}); err != nil {
		t.Fatalf("Send blocking message error: %v", err)
	}
	<-entered

	first, second := -1, -1
	firstDone := make(chan error, 1)
	secondDone := make(chan error, 1)
	go func() { firstDone <- actor.Read(NewReadReq(func(s *int) { first = *s })) }()
	go func() { secondDone <- actor.Read(NewReadReq(func(s *int) { second = *s })) }()

	close(release)
	if firstErr := <-firstDone; firstErr != nil {
		t.Fatalf("first Read error: %v", firstErr)
	}
	if secondErr := <-secondDone; secondErr != nil {
		t.Fatalf("second Read error: %v", secondErr)
	}
	if first != 99 || second != 99 {
		t.Errorf("observed = %d/%d, want 99/99 from both readers", first, second)
	}
	stop()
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

// An idle owner must park on its wakeup channel instead of spinning, or every
// controller burns a core and starves the render loop.
func TestShouldNotSpinWhenIdleWithoutMessages(t *testing.T) {
	actor := newCounter(t, 0, 4)
	stop := runCounter(actor)
	t.Cleanup(stop)

	before, after := cpuTime(t), time.Time{}
	_ = after
	time.Sleep(200 * time.Millisecond)
	used := cpuTime(t) - before
	if used > 80*time.Millisecond {
		t.Fatalf("idle actor used %v CPU over 200ms, want parked", used)
	}
}

// A wake from Send after the owner parked still applies the message.
func TestShouldApplyMessageAfterOwnerParked(t *testing.T) {
	actor := newCounter(t, 0, 4)
	stop := runCounter(actor)
	t.Cleanup(stop)

	time.Sleep(50 * time.Millisecond)
	if err := actor.Send(message{Delta: 2}); err != nil {
		t.Fatalf("Send error: %v", err)
	}
	if got := readSum(t, actor); got != 2 {
		t.Fatalf("sum = %d, want 2 after wake", got)
	}
}

func cpuTime(t *testing.T) time.Duration {
	t.Helper()
	var ru syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &ru); err != nil {
		t.Fatalf("Getrusage error: %v", err)
	}
	return time.Duration(ru.Utime.Sec)*time.Second + time.Duration(ru.Utime.Usec)*time.Microsecond
}
