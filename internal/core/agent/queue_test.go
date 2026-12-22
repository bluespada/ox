package agent

import (
	"errors"
	"reflect"
	"testing"
)

func TestShouldRejectEmptyMessageWhenEnqueue(t *testing.T) {
	q := NewQueue(QueueOneAtATime, 0, 0, 0)
	if err := q.Enqueue(""); !errors.Is(err, ErrEmptyMessage) {
		t.Fatalf("Enqueue error = %v, want ErrEmptyMessage", err)
	}
	if got := q.Len(); got != 0 {
		t.Fatalf("Len = %d, want 0", got)
	}
}

func TestShouldRejectMessagePastItemLimitWhenEnqueue(t *testing.T) {
	q := NewQueue(QueueOneAtATime, 0, 4, 0)
	if err := q.Enqueue("12345"); !errors.Is(err, ErrMessageTooLarge) {
		t.Fatalf("Enqueue error = %v, want ErrMessageTooLarge", err)
	}
	if err := q.Enqueue("1234"); err != nil {
		t.Fatalf("Enqueue at limit error = %v, want nil", err)
	}
}

func TestShouldRejectEnqueueWhenItemLimitReached(t *testing.T) {
	q := NewQueue(QueueOneAtATime, 2, 0, 0)
	if err := q.Enqueue("a"); err != nil {
		t.Fatalf("first Enqueue error = %v", err)
	}
	if err := q.Enqueue("b"); err != nil {
		t.Fatalf("second Enqueue error = %v", err)
	}
	if err := q.Enqueue("c"); !errors.Is(err, ErrQueueFull) {
		t.Fatalf("third Enqueue error = %v, want ErrQueueFull", err)
	}
	if got := q.Snapshot(); !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Fatalf("Snapshot = %v, want [a b]", got)
	}
}

func TestShouldRejectEnqueueWhenByteLimitReached(t *testing.T) {
	q := NewQueue(QueueOneAtATime, 0, 0, 5)
	if err := q.Enqueue("abc"); err != nil {
		t.Fatalf("Enqueue error = %v", err)
	}
	if err := q.Enqueue("def"); !errors.Is(err, ErrQueueFull) {
		t.Fatalf("Enqueue over bytes error = %v, want ErrQueueFull", err)
	}
	if err := q.Enqueue("de"); err != nil {
		t.Fatalf("Enqueue at byte limit error = %v, want nil", err)
	}
}

func TestShouldDrainOldestOnlyWhenOneAtATime(t *testing.T) {
	q := NewQueue(QueueOneAtATime, 0, 0, 0)
	_ = q.Enqueue("a")
	_ = q.Enqueue("b")
	if got := q.Drain(); !reflect.DeepEqual(got, []string{"a"}) {
		t.Fatalf("Drain = %v, want [a]", got)
	}
	if got := q.Drain(); !reflect.DeepEqual(got, []string{"b"}) {
		t.Fatalf("second Drain = %v, want [b]", got)
	}
	if got := q.Drain(); got != nil {
		t.Fatalf("Drain empty = %v, want nil", got)
	}
}

func TestShouldDrainEveryMessageWhenAll(t *testing.T) {
	q := NewQueue(QueueAll, 0, 0, 0)
	_ = q.Enqueue("a")
	_ = q.Enqueue("b")
	if got := q.Drain(); !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Fatalf("Drain = %v, want [a b]", got)
	}
	if got := q.Len(); got != 0 {
		t.Fatalf("Len = %d, want 0", got)
	}
}

func TestShouldFreeBytesWhenDrained(t *testing.T) {
	q := NewQueue(QueueAll, 0, 0, 3)
	_ = q.Enqueue("abc")
	_ = q.Drain()
	if err := q.Enqueue("xyz"); err != nil {
		t.Fatalf("Enqueue after drain error = %v, want nil", err)
	}
}

func TestShouldReturnNewestWhenDequeueLast(t *testing.T) {
	q := NewQueue(QueueOneAtATime, 0, 0, 0)
	text, ok := q.DequeueLast()
	if ok || text != "" {
		t.Fatalf("DequeueLast empty = %q/%v, want empty/false", text, ok)
	}
	_ = q.Enqueue("a")
	_ = q.Enqueue("b")
	text, ok = q.DequeueLast()
	if !ok || text != "b" {
		t.Fatalf("DequeueLast = %q/%v, want b/true", text, ok)
	}
	if got := q.Snapshot(); !reflect.DeepEqual(got, []string{"a"}) {
		t.Fatalf("Snapshot = %v, want [a]", got)
	}
}

func TestShouldReturnAllOldestFirstWhenCleared(t *testing.T) {
	q := NewQueue(QueueOneAtATime, 0, 0, 0)
	_ = q.Enqueue("a")
	_ = q.Enqueue("b")
	if got := q.Clear(); !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Fatalf("Clear = %v, want [a b]", got)
	}
	if got := q.Len(); got != 0 {
		t.Fatalf("Len = %d, want 0", got)
	}
}

func TestShouldSwitchDrainModeWhenSetMode(t *testing.T) {
	q := NewQueue(QueueOneAtATime, 0, 0, 0)
	_ = q.Enqueue("a")
	_ = q.Enqueue("b")
	q.SetMode(QueueAll)
	if got := q.Drain(); !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Fatalf("Drain = %v, want [a b]", got)
	}
	q.SetMode("bogus")
	_ = q.Enqueue("c")
	_ = q.Enqueue("d")
	if got := q.Drain(); !reflect.DeepEqual(got, []string{"c"}) {
		t.Fatalf("Drain after unknown mode = %v, want [c]", got)
	}
}

func TestShouldCopyItemsWhenSnapshot(t *testing.T) {
	q := NewQueue(QueueOneAtATime, 0, 0, 0)
	_ = q.Enqueue("a")
	snap := q.Snapshot()
	snap[0] = "changed"
	if got := q.Snapshot(); !reflect.DeepEqual(got, []string{"a"}) {
		t.Fatalf("Snapshot = %v, want [a]", got)
	}
}
