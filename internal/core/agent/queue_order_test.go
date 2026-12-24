package agent

import (
	"errors"
	"testing"
)

func TestShouldDrainSteeringBeforeFollowUpRegardlessOfEnqueueOrder(t *testing.T) {
	q := NewOrderedQueue(QueueOneAtATime, QueueOneAtATime, 0, 0, 0)
	if err := q.Enqueue("follow first", ModeFollowUp); err != nil {
		t.Fatalf("Enqueue error: %v", err)
	}
	if err := q.Enqueue("steer second", ModeSteer); err != nil {
		t.Fatalf("Enqueue error: %v", err)
	}

	steered := q.Steering().Drain()
	if len(steered) != 1 || steered[0] != "steer second" {
		t.Fatalf("Steering().Drain() = %v, want [steer second]", steered)
	}
	followed := q.FollowUp().Drain()
	if len(followed) != 1 || followed[0] != "follow first" {
		t.Fatalf("FollowUp().Drain() = %v, want [follow first]", followed)
	}
}

func TestShouldPopOldestInEnqueueOrderWhenBothModesQueued(t *testing.T) {
	q := NewOrderedQueue(QueueOneAtATime, QueueOneAtATime, 0, 0, 0)
	for _, item := range []OrderedItem{{Mode: ModeSteer, Text: "a"}, {Mode: ModeFollowUp, Text: "b"}, {Mode: ModeSteer, Text: "c"}} {
		if err := q.Enqueue(item.Text, item.Mode); err != nil {
			t.Fatalf("Enqueue error: %v", err)
		}
	}

	want := []OrderedItem{{Mode: ModeSteer, Text: "a"}, {Mode: ModeFollowUp, Text: "b"}, {Mode: ModeSteer, Text: "c"}}
	for _, expected := range want {
		got, ok := q.PopNext()
		if !ok || got != expected {
			t.Fatalf("PopNext() = %+v/%v, want %+v/true", got, ok, expected)
		}
	}
	if _, ok := q.PopNext(); ok {
		t.Fatal("PopNext() on empty = true, want false")
	}
}

func TestShouldReportEmptyWhenPoppingFromEmptyQueue(t *testing.T) {
	q := NewOrderedQueue(QueueOneAtATime, QueueOneAtATime, 0, 0, 0)

	if got, ok := q.PopNext(); ok || got != (OrderedItem{}) {
		t.Fatalf("PopNext() = %+v/%v, want zero/false", got, ok)
	}
}

func TestShouldRejectAndNotRecordWhenEnqueueFails(t *testing.T) {
	q := NewOrderedQueue(QueueOneAtATime, QueueOneAtATime, 1, 0, 0)
	if err := q.Enqueue("a", ModeSteer); err != nil {
		t.Fatalf("Enqueue error: %v", err)
	}
	if err := q.Enqueue("b", ModeSteer); !errors.Is(err, ErrQueueFull) {
		t.Fatalf("second Enqueue error = %v, want ErrQueueFull", err)
	}
	if got := q.Len(); got != 1 {
		t.Fatalf("Len() = %d, want 1 after the rejected message", got)
	}
	if got, ok := q.PopNext(); !ok || got.Text != "a" {
		t.Fatalf("PopNext() = %+v/%v, want a/true", got, ok)
	}
	if _, ok := q.PopNext(); ok {
		t.Fatal("PopNext() returned a rejected message")
	}
}

func TestShouldClearBothQueuesWhenFlushed(t *testing.T) {
	q := NewOrderedQueue(QueueOneAtATime, QueueOneAtATime, 0, 0, 0)
	if err := q.Enqueue("a", ModeSteer); err != nil {
		t.Fatalf("Enqueue error: %v", err)
	}
	if err := q.Enqueue("b", ModeFollowUp); err != nil {
		t.Fatalf("Enqueue error: %v", err)
	}

	items := q.Flush()

	if len(items) != 2 || items[0].Text != "a" || items[1].Text != "b" {
		t.Fatalf("Flush() = %+v, want [a b] oldest first", items)
	}
	if q.Steering().Len() != 0 || q.FollowUp().Len() != 0 {
		t.Fatalf("queues after Flush = %d/%d, want 0/0", q.Steering().Len(), q.FollowUp().Len())
	}
	if q.Len() != 0 {
		t.Fatalf("Len() after Flush = %d, want 0", q.Len())
	}
}

func TestShouldForgetTextWhenDelivered(t *testing.T) {
	q := NewOrderedQueue(QueueOneAtATime, QueueOneAtATime, 0, 0, 0)
	if err := q.Enqueue("a", ModeSteer); err != nil {
		t.Fatalf("Enqueue error: %v", err)
	}
	if err := q.Enqueue("b", ModeSteer); err != nil {
		t.Fatalf("Enqueue error: %v", err)
	}
	q.Steering().Drain()

	q.Delivered("a")

	items := q.Flush()
	if len(items) != 1 || items[0].Text != "b" {
		t.Fatalf("Flush() after Delivered = %+v, want [b]", items)
	}
}

func TestShouldDefaultToSteerWhenModeIsUnknown(t *testing.T) {
	q := NewOrderedQueue(QueueOneAtATime, QueueOneAtATime, 0, 0, 0)

	if err := q.Enqueue("a", "bogus"); err != nil {
		t.Fatalf("Enqueue error: %v", err)
	}
	if got := q.Steering().Len(); got != 1 {
		t.Fatalf("steering len = %d, want 1 for an unknown mode", got)
	}
	if got, ok := q.PopNext(); !ok || got.Mode != ModeSteer {
		t.Fatalf("PopNext() = %+v/%v, want steer mode", got, ok)
	}
}
