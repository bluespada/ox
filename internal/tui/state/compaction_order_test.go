package state

import (
	"testing"

	"github.com/bluespada/ox/internal/schema/events"
	"github.com/bluespada/ox/internal/schema/events/payload"
)

func TestShouldApplyCompactionEventsInSeqOrderWhenTheyArriveOutOfOrder(t *testing.T) {
	store := New(State{})
	LoadTranscript(store, []Entry{{Role: RoleUser, Text: "old"}})
	r := NewReducer(store)

	r.ApplyCompaction(payload.CompactionPayload{Seq: 2, Type: events.EventSessionCompactResult, Summary: "summary", TokensAfter: 10, DropRows: 1})
	r.ApplyCompaction(payload.CompactionPayload{Seq: 3, Type: events.EventSessionCompact})
	r.ApplyCompaction(payload.CompactionPayload{Seq: 1, Type: events.EventSessionCompactStart})

	entries := store.Get().Entries
	if len(entries) != 1 || entries[0].Role != RoleCompact {
		t.Fatalf("entries = %+v, want the compact row applied after the start event arrived", entries)
	}
	if got := store.Get().Status.Activity; got != "" {
		t.Fatalf("Activity = %q, want cleared once the end event landed last", got)
	}
}

func TestShouldKeepActivityWhileCompactionHasNotEnded(t *testing.T) {
	store := New(State{})
	r := NewReducer(store)
	r.ApplyCompaction(payload.CompactionPayload{Seq: 1, Type: events.EventSessionCompactStart})
	if got := store.Get().Status.Activity; got != "Compacting context" {
		t.Fatalf("Activity = %q, want the compaction named while it runs", got)
	}
	r.ApplyCompaction(payload.CompactionPayload{Seq: 2, Type: events.EventSessionCompact})
	if got := store.Get().Status.Activity; got != "" {
		t.Fatalf("Activity = %q, want cleared when the compaction ends", got)
	}
}
