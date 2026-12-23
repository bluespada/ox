package state

import (
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bluespada/ox/internal/schema/events"
	"github.com/bluespada/ox/internal/schema/events/payload"
)

func TestReducerFoldsOrderedTurnEventsIntoStore(t *testing.T) {
	store := New(State{})
	Submit(store, "hi")
	r := NewReducer(store)

	r.Apply(payload.TurnEvent{Seq: 1, Type: events.EventTextDelta, Text: "let me look"})
	r.Apply(payload.TurnEvent{Seq: 2, Type: events.EventToolCallStart, Name: "codemode"})
	r.Apply(payload.TurnEvent{Seq: 3, Type: events.EventToolCallEnd, Name: "codemode", Result: "ok"})
	r.Apply(payload.TurnEvent{Seq: 4, Type: events.EventTextDelta, Text: "done"})
	r.Apply(payload.TurnEvent{Seq: 5, Type: events.EventTurnEnd})

	entries := store.Get().Entries
	if len(entries) != 4 {
		t.Fatalf("entries = %+v, want user, assistant, tool, assistant", entries)
	}
	if entries[1].Text != "let me look" || entries[1].Pending || entries[3].Text != "done" {
		t.Fatalf("entries = %+v, want text split around the tool", entries)
	}
	if entries[2].Role != RoleTool || entries[2].Result != "ok" || entries[2].Pending {
		t.Fatalf("tool entry = %+v, want settled tool with result", entries[2])
	}
	if store.Get().Status.Busy {
		t.Fatal("busy = true after turn end")
	}
}

func TestReducerRestoresOrderFromSeqWhenTheyArriveOutOfOrder(t *testing.T) {
	store := New(State{})
	Submit(store, "hi")
	r := NewReducer(store)

	r.Apply(payload.TurnEvent{Seq: 3, Type: events.EventToolCallEnd, Name: "shell", Result: "ok"})
	r.Apply(payload.TurnEvent{Seq: 1, Type: events.EventTextDelta, Text: "before "})
	r.Apply(payload.TurnEvent{Seq: 4, Type: events.EventTextDelta, Text: "after"})
	r.Apply(payload.TurnEvent{Seq: 2, Type: events.EventToolCallStart, Name: "shell"})
	r.Apply(payload.TurnEvent{Seq: 5, Type: events.EventTurnEnd})

	entries := store.Get().Entries
	if len(entries) != 4 {
		t.Fatalf("entries = %+v, want user, assistant, tool, assistant", entries)
	}
	if entries[1].Text != "before " || entries[3].Text != "after" {
		t.Fatalf("entries = %+v, want text split around the tool in seq order", entries)
	}
	if entries[2].Role != RoleTool || entries[2].Result != "ok" {
		t.Fatalf("tool entry = %+v, want settled tool", entries[2])
	}
}

func TestReducerSettlesNestedToolEntriesByIndex(t *testing.T) {
	store := New(State{})
	Submit(store, "hi")
	r := NewReducer(store)

	r.Apply(payload.TurnEvent{Seq: 1, Type: events.EventToolCallStart, Name: "outer"})
	r.Apply(payload.TurnEvent{Seq: 2, Type: events.EventToolCallStart, Name: "inner"})
	r.Apply(payload.TurnEvent{Seq: 3, Type: events.EventToolCallEnd, Name: "inner", Result: "inner-ok"})
	r.Apply(payload.TurnEvent{Seq: 4, Type: events.EventToolCallEnd, Name: "outer", Result: "outer-ok"})

	entries := store.Get().Entries
	if entries[1].Name != "outer" || entries[1].Result != "outer-ok" {
		t.Fatalf("outer entry = %+v, want outer-ok", entries[1])
	}
	if entries[2].Name != "inner" || entries[2].Result != "inner-ok" {
		t.Fatalf("inner entry = %+v, want inner-ok", entries[2])
	}
}

func TestReducerMarksCanceledToolAndFinishesTurnWithError(t *testing.T) {
	store := New(State{})
	Submit(store, "hi")
	r := NewReducer(store)

	r.Apply(payload.TurnEvent{Seq: 1, Type: events.EventToolCallStart, Name: "shell"})
	r.Apply(payload.TurnEvent{Seq: 2, Type: events.EventToolCallCanceled, Name: "shell", Canceled: true})
	r.Apply(payload.TurnEvent{Seq: 3, Type: events.EventTurnCanceled, Error: "canceled"})

	entries := store.Get().Entries
	if !entries[1].Cancelled || entries[1].Pending {
		t.Fatalf("tool entry = %+v, want canceled and settled", entries[1])
	}
	if store.Get().Status.Busy {
		t.Fatal("busy = true after canceled turn")
	}
}

func TestDeliverQueuedUpdatesInOneNotification(t *testing.T) {
	store := New(State{})
	Enqueue(store, "queued", "steer")
	notified := 0
	store.Subscribe(func() { notified++ })
	if !DeliverQueued(store, "queued") {
		t.Fatal("DeliverQueued = false, want true for a queued message")
	}
	if notified != 1 {
		t.Fatalf("notified = %d, want 1: queue removal and user entry are one Update", notified)
	}
	st := store.Get()
	if len(st.Queue) != 0 {
		t.Fatalf("queue = %+v, want empty", st.Queue)
	}
	if len(st.Entries) != 2 || st.Entries[0].Text != "queued" || !st.Entries[1].Pending {
		t.Fatalf("entries = %+v, want user entry then pending assistant", st.Entries)
	}
}

func TestReducerFoldsConcurrentAppliesInSeqOrder(t *testing.T) {
	store := New(State{})
	Submit(store, "hi")
	r := NewReducer(store)

	const n = 40
	done := make(chan struct{})
	for i := 1; i <= n; i++ {
		// Reverse order so every goroutine waits on the one before it.
		seq := n + 1 - i
		go func() {
			defer func() { done <- struct{}{} }()
			for j := 0; j < 50; j++ {
				r.Apply(payload.TurnEvent{Seq: uint64(seq), Type: events.EventTextDelta, Text: fmt.Sprintf("%d,", seq)})
			}
		}()
	}
	for i := 0; i < n; i++ {
		<-done
	}
	var want string
	for i := 1; i <= n; i++ {
		want += fmt.Sprintf("%d,", i)
	}
	if got := store.Get().Entries[1].Text; got != want {
		t.Fatalf("text = %q, want seq order %q", got, want)
	}
}

func TestReducerDoesNotDeadlockWhenSubscriberReenters(t *testing.T) {
	store := New(State{})
	Submit(store, "hi")
	r := NewReducer(store)
	var reentered atomic.Bool
	store.Subscribe(func() {
		if store.Get().Entries[1].Text == "a" && reentered.CompareAndSwap(false, true) {
			r.Apply(payload.TurnEvent{Seq: 2, Type: events.EventTextDelta, Text: "b"})
		}
	})
	done := make(chan struct{})
	go func() {
		r.Apply(payload.TurnEvent{Seq: 1, Type: events.EventTextDelta, Text: "a"})
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Apply deadlocked on a re-entrant subscriber")
	}
	if got := store.Get().Entries[1].Text; got != "ab" {
		t.Fatalf("text = %q, want ab", got)
	}
}

func TestReducerDropsDuplicateSeq(t *testing.T) {
	store := New(State{})
	Submit(store, "hi")
	r := NewReducer(store)

	r.Apply(payload.TurnEvent{Seq: 1, Type: events.EventTextDelta, Text: "a"})
	r.Apply(payload.TurnEvent{Seq: 1, Type: events.EventTextDelta, Text: "a"})
	r.Apply(payload.TurnEvent{Seq: 2, Type: events.EventTextDelta, Text: "b"})

	entries := store.Get().Entries
	if entries[1].Text != "ab" {
		t.Fatalf("entry = %+v, want ab", entries[1])
	}
}
