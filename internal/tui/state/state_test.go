package state

import (
	"testing"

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
