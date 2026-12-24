package state

import (
	"testing"

	"github.com/bluespada/ox/internal/schema/events"
	"github.com/bluespada/ox/internal/schema/events/payload"
)

func TestShouldReplaceTranscriptWithSummaryWhenCompactionCompletes(t *testing.T) {
	store := New(State{})
	Submit(store, "old question")
	AssistantDelta(store, "old answer")
	FinishTurn(store, "")
	LoadTranscript(store, []Entry{
		{Role: RoleUser, Text: "old question"},
		{Role: RoleAssistant, Text: "old answer"},
		{Role: RoleUser, Text: "kept question"},
		{Role: RoleAssistant, Text: "kept answer"},
	})
	r := NewReducer(store)
	r.ApplyCompaction(payload.CompactionPayload{
		Type:         events.EventSessionCompactResult,
		Reason:       payload.ReasonManual,
		TokensBefore: 12000,
		TokensAfter:  3000,
		Summary:      "## Goal\nship it",
		DropRows:     2,
	})

	entries := store.Get().Entries
	if len(entries) != 3 {
		t.Fatalf("entries = %+v, want the two kept rows plus the compact row at the leaf", entries)
	}
	if entries[0].Text != "kept question" || entries[1].Text != "kept answer" {
		t.Fatalf("kept rows = %+v, want the kept tail above the compact row", entries[:2])
	}
	if entries[2].Role != RoleCompact || entries[2].Text != "## Goal\nship it" {
		t.Fatalf("last entry = %+v, want the compact row at the leaf with the summary", entries[2])
	}
	if entries[2].TokensBefore != 12000 || entries[2].TokensAfter != 3000 {
		t.Fatalf("compact entry tokens = %d -> %d, want 12000 -> 3000", entries[2].TokensBefore, entries[2].TokensAfter)
	}
}

func TestShouldUpdateContextUsedWhenCompactionCompletes(t *testing.T) {
	store := New(State{})
	store.Update(func(st *State) {
		st.Status.ContextUsed = 15000
		st.Status.ContextWindow = 200000
	})
	r := NewReducer(store)
	r.ApplyCompaction(payload.CompactionPayload{
		Type:        events.EventSessionCompactResult,
		TokensAfter: 2500,
		Summary:     "summary",
	})
	if got := store.Get().Status.ContextUsed; got != 2500 {
		t.Fatalf("ContextUsed = %d, want 2500 after compaction", got)
	}
	if got := store.Get().Status.ContextWindow; got != 200000 {
		t.Fatalf("ContextWindow = %d, want the window kept at 200000", got)
	}
}

func TestShouldShowActivityWhileCompactionRuns(t *testing.T) {
	store := New(State{})
	r := NewReducer(store)
	r.ApplyCompaction(payload.CompactionPayload{Type: events.EventSessionCompactStart, Reason: payload.ReasonManual})
	if got := store.Get().Status.Activity; got != "Compacting context" {
		t.Fatalf("Activity = %q, want Compacting context during the run", got)
	}
	if !store.Get().Status.Compacting {
		t.Fatal("Compacting = false, want true during the run")
	}
	r.ApplyCompaction(payload.CompactionPayload{Type: events.EventSessionCompact, Reason: payload.ReasonManual})
	if got := store.Get().Status.Activity; got != "" {
		t.Fatalf("Activity = %q, want cleared when compaction ends", got)
	}
	if store.Get().Status.Compacting {
		t.Fatal("Compacting = true, want false when compaction ends")
	}
}

func TestShouldKeepTranscriptWhenCompactionFails(t *testing.T) {
	store := New(State{})
	LoadTranscript(store, []Entry{{Role: RoleUser, Text: "still here"}})
	r := NewReducer(store)
	r.ApplyCompaction(payload.CompactionPayload{
		Type:   events.EventSessionCompactErr,
		Reason: payload.ReasonThreshold,
		Error:  "provider down",
	})
	entries := store.Get().Entries
	if len(entries) != 2 {
		t.Fatalf("entries = %+v, want the transcript kept plus a failure note", entries)
	}
	if entries[0].Text != "still here" {
		t.Fatalf("entries[0] = %+v, want the original transcript row", entries[0])
	}
	if entries[1].Role != RoleSystem || entries[1].Text != "compaction failed: provider down" {
		t.Fatalf("failure note = %+v, want a system row naming the error", entries[1])
	}
	if got := store.Get().Status.Activity; got != "" {
		t.Fatalf("Activity = %q, want cleared after a failed compaction", got)
	}
	if store.Get().Status.Compacting {
		t.Fatal("Compacting = true, want false after a failed compaction")
	}
}
