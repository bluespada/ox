package state

import "testing"

// Contract: FinishTurn settles every pending entry, not only the last one.
// A queued message delivered mid-turn calls recordUser and appends a fresh
// pending assistant placeholder, so the transcript can hold two pending
// assistant entries when the turn ends. A leftover pending entry keeps an
// unbounded animation alive and draws frames forever on an idle screen.
func TestShouldSettleEveryPendingEntryWhenTurnFinishes(t *testing.T) {
	store := New(State{})
	Submit(store, "first")
	AssistantDelta(store, "part one")
	DeliverQueued(store, "queued steer")
	AssistantDelta(store, "part two")

	FinishTurn(store, "")

	entries := store.Get().Entries
	if entries[1].Pending {
		t.Fatalf("first assistant entry = %+v, want settled", entries[1])
	}
	if entries[3].Pending {
		t.Fatalf("second assistant entry = %+v, want settled", entries[3])
	}
}

// Contract: the other side — a settled entry keeps its text and a pending
// tool entry is settled too, so finishing never drops content.
func TestShouldKeepAssistantTextWhenTurnFinishes(t *testing.T) {
	store := New(State{})
	Submit(store, "first")
	AssistantDelta(store, "part one")
	DeliverQueued(store, "queued steer")
	AssistantDelta(store, "part two")

	FinishTurn(store, "")

	entries := store.Get().Entries
	if entries[1].Text != "part one" || entries[3].Text != "part two" {
		t.Fatalf("entries = %+v, want both assistant texts kept", entries)
	}
	if store.Get().Status.Busy {
		t.Fatal("busy = true after turn end")
	}
}
