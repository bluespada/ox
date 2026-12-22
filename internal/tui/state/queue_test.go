package state

import (
	"testing"

	"github.com/bluespada/ox/internal/schema/events/payload"
)

func TestShouldAppendQueuedAndClearDraftWhenEnqueue(t *testing.T) {
	store := New(State{Draft: "typed"})
	Enqueue(store, "later", payload.ModeFollowUp)
	st := store.Get()
	if len(st.Queue) != 1 || st.Queue[0] != (Queued{Text: "later", Mode: "followup"}) {
		t.Fatalf("queue = %+v, want [later followup]", st.Queue)
	}
	if st.Draft != "" {
		t.Fatalf("draft = %q, want cleared", st.Draft)
	}
}

func TestShouldMoveMatchingQueuedIntoTranscriptWhenDelivered(t *testing.T) {
	store := New(State{Queue: []Queued{{Text: "a", Mode: "steer"}, {Text: "b", Mode: "steer"}}})
	if !DeliverQueued(store, "b") {
		t.Fatal("DeliverQueued returned false, want true")
	}
	st := store.Get()
	if len(st.Queue) != 1 || st.Queue[0].Text != "a" {
		t.Fatalf("queue = %+v, want [a]", st.Queue)
	}
	if len(st.Entries) != 2 || st.Entries[0].Role != RoleUser || st.Entries[0].Text != "b" || st.Entries[1].Role != RoleAssistant || !st.Entries[1].Pending {
		t.Fatalf("entries = %+v, want user b and pending assistant", st.Entries)
	}
	if !st.Status.Busy {
		t.Fatal("busy = false, want true after a delivery")
	}
}

func TestShouldAppendUserEntryWhenDeliveredMissingFromQueue(t *testing.T) {
	store := New(State{})
	if DeliverQueued(store, "ghost") {
		t.Fatal("DeliverQueued returned true for a message not queued")
	}
	if entries := store.Get().Entries; len(entries) != 2 || entries[0].Text != "ghost" {
		t.Fatalf("entries = %+v, want user ghost recorded", entries)
	}
}

func TestShouldAppendSystemNoteWhenNote(t *testing.T) {
	store := New(State{})
	Note(store, "queue is full")
	entries := store.Get().Entries
	if len(entries) != 1 || entries[0].Role != RoleSystem || entries[0].Text != "queue is full" {
		t.Fatalf("entries = %+v, want one system note", entries)
	}
}

func TestShouldEmptyQueueWhenClearQueue(t *testing.T) {
	store := New(State{Queue: []Queued{{Text: "a", Mode: "steer"}}})
	ClearQueue(store)
	if got := store.Get().Queue; len(got) != 0 {
		t.Fatalf("queue = %+v, want empty", got)
	}
}
