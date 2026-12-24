package state

import (
	"errors"
	"testing"
)

func TestShouldKeepEarlierMessageWhenLaterSendFillsTheLastSlot(t *testing.T) {
	actor := newCounter(t, 0, 2)
	for _, delta := range []int{1, 2} {
		if err := actor.Send(message{Delta: delta}); err != nil {
			t.Fatalf("Send %d error: %v", delta, err)
		}
	}
	if err := actor.Send(message{Delta: 9}); !errors.Is(err, ErrFull) {
		t.Fatalf("overflow Send = %v, want ErrFull", err)
	}
	stop := runCounter(actor)

	if got := readSum(t, actor); got != 3 {
		t.Errorf("sum = %d, want 3 (the rejected message must not replace an accepted one)", got)
	}
	stop()
}

func TestShouldNotApplyMessageTwiceWhenRingWrapsAround(t *testing.T) {
	actor := newCounter(t, 0, 2)
	stop := runCounter(actor)
	for i := 0; i < 6; i++ {
		if err := actor.Send(message{Delta: 1}); err != nil {
			t.Fatalf("Send %d error: %v", i, err)
		}
		if got := readSum(t, actor); got != i+1 {
			t.Fatalf("sum after send %d = %d, want %d", i, got, i+1)
		}
	}
	stop()
}

// A Send that returned before Read was called published its message first,
// so the read must observe it even when the owner saw the ring empty a moment
// earlier.
func TestShouldObserveMessageWhenReadFollowsSendWithNoIdleStep(t *testing.T) {
	actor := newCounter(t, 0, 8)
	stop := runCounter(actor)
	got := -1
	req := NewReadReq(func(s *int) { got = *s })
	observed := make([]int, 0, 200)
	for i := 1; i <= 200; i++ {
		if err := actor.Send(message{Delta: 1}); err != nil {
			t.Fatalf("Send %d error: %v", i, err)
		}
		if err := actor.Read(req); err != nil {
			t.Fatalf("Read %d error: %v", i, err)
		}
		observed = append(observed, got)
	}
	stop()

	for i, got := range observed {
		if got != i+1 {
			t.Fatalf("read %d observed %d, want %d (the Send returned before Read)", i+1, got, i+1)
		}
	}
}

func TestShouldKeepInitialStateWhenReadRunsBeforeAnyMessage(t *testing.T) {
	actor := newCounter(t, 11, 4)
	stop := runCounter(actor)

	if got := readSum(t, actor); got != 11 {
		t.Errorf("initial read = %d, want 11", got)
	}
	stop()
}

func TestShouldApplyAllPendingMessagesBeforeCloseReturns(t *testing.T) {
	actor := newCounter(t, 0, 4)
	stop := runCounter(actor)
	if err := actor.Send(message{Delta: 5}); err != nil {
		t.Fatalf("Send error: %v", err)
	}
	stop()

	applied := 0
	if err := actor.Read(NewReadReq(func(s *int) { applied = *s })); !errors.Is(err, ErrClosed) {
		t.Errorf("Read after stop = %v, want ErrClosed", err)
	}
	if applied != 0 {
		t.Errorf("state read after stop = %d, want 0 (reads are refused)", applied)
	}
}
