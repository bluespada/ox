package agent

import (
	"errors"
	"testing"
)

func TestShouldRejectOversizeBeforeCheckingQueueFullWhenBothLimitsHit(t *testing.T) {
	q := NewQueue(QueueOneAtATime, 1, 4, 0)
	if err := q.Enqueue("abcd"); err != nil {
		t.Fatalf("first Enqueue error = %v", err)
	}
	if err := q.Enqueue("abcde"); !errors.Is(err, ErrMessageTooLarge) {
		t.Fatalf("Enqueue error = %v, want ErrMessageTooLarge", err)
	}
}

func TestShouldAcceptExactByteLimitWhenEnqueue(t *testing.T) {
	q := NewQueue(QueueOneAtATime, 0, 0, 4)
	if err := q.Enqueue("abcd"); err != nil {
		t.Fatalf("Enqueue at byte limit error = %v, want nil", err)
	}
	if err := q.Enqueue("e"); !errors.Is(err, ErrQueueFull) {
		t.Fatalf("Enqueue over byte limit error = %v, want ErrQueueFull", err)
	}
}

func TestShouldKeepRemainingWhenOneAtATimeDrainsFromFront(t *testing.T) {
	q := NewQueue(QueueOneAtATime, 0, 0, 0)
	_ = q.Enqueue("a")
	_ = q.Enqueue("b")
	_ = q.Enqueue("c")
	_ = q.Drain()
	if got := q.Snapshot(); len(got) != 2 || got[0] != "b" || got[1] != "c" {
		t.Fatalf("Snapshot = %v, want [b c]", got)
	}
}

func TestShouldReturnItemsOldestFirstWhenClearEmptiesQueue(t *testing.T) {
	q := NewQueue(QueueOneAtATime, 0, 0, 0)
	_ = q.Enqueue("a")
	_ = q.Enqueue("b")
	_ = q.Enqueue("c")
	got := q.Clear()
	if len(got) != 3 || got[0] != "a" || got[2] != "c" {
		t.Fatalf("Clear = %v, want [a b c]", got)
	}
	if got := q.Clear(); got != nil {
		t.Fatalf("second Clear = %v, want nil", got)
	}
}

func TestShouldAllowEnqueueAfterDequeueLastFreesBytes(t *testing.T) {
	q := NewQueue(QueueOneAtATime, 1, 0, 4)
	_ = q.Enqueue("abcd")
	text, ok := q.DequeueLast()
	if !ok || text != "abcd" {
		t.Fatalf("DequeueLast = %q/%v, want abcd/true", text, ok)
	}
	if err := q.Enqueue("efgh"); err != nil {
		t.Fatalf("Enqueue after DequeueLast error = %v, want nil", err)
	}
}

func TestShouldDefaultUnknownModeToOneAtATimeWhenNewQueue(t *testing.T) {
	q := NewQueue("unknown", 0, 0, 0)
	_ = q.Enqueue("a")
	_ = q.Enqueue("b")
	if got := q.Drain(); len(got) != 1 || got[0] != "a" {
		t.Fatalf("Drain = %v, want [a]", got)
	}
}

func TestShouldReturnOldestWhenPopRegardlessOfMode(t *testing.T) {
	q := NewQueue(QueueOneAtATime, 0, 0, 0)
	_ = q.Enqueue("a")
	_ = q.Enqueue("b")
	text, ok := q.Pop()
	if !ok || text != "a" {
		t.Fatalf("Pop = %q/%v, want a/true", text, ok)
	}
	if got := q.Snapshot(); len(got) != 1 || got[0] != "b" {
		t.Fatalf("Snapshot = %v, want [b]", got)
	}
}

func TestShouldReturnEmptyWhenPopOnEmptyQueue(t *testing.T) {
	q := NewQueue(QueueAll, 0, 0, 0)
	if text, ok := q.Pop(); ok || text != "" {
		t.Fatalf("Pop = %q/%v, want empty/false", text, ok)
	}
}

func TestShouldRestoreByteBudgetWhenPopFreesSpace(t *testing.T) {
	q := NewQueue(QueueOneAtATime, 0, 0, 2)
	_ = q.Enqueue("ab")
	if _, ok := q.Pop(); !ok {
		t.Fatal("Pop returned false")
	}
	if err := q.Enqueue("cd"); err != nil {
		t.Fatalf("Enqueue after Pop error = %v, want nil", err)
	}
}
