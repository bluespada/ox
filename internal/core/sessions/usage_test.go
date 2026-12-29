package sessions

import (
	"context"
	"strings"
	"testing"

	"github.com/bluespada/ox/internal/protocol"
)

// Contract: UsageTotals reports the session's cumulative spend across every
// committed turn, including turns a compaction superseded, plus the active
// context size from the newest response after the last compaction and the
// committed turn count. Staged rows of a running turn count toward Session and
// Turns but never toward ContextUsed.

func usageTurn(t *testing.T, store *Store, usage *protocol.Usage) {
	t.Helper()
	user := protocol.Message{Role: protocol.RoleUser, Text: "ask"}
	if _, err := store.StageMessage(&user, &MessageMeta{}); err != nil {
		t.Fatalf("StageMessage(user) error = %v", err)
	}
	assistant := protocol.Message{Role: protocol.RoleAssistant, Text: "answer"}
	if _, err := store.StageMessage(&assistant, &MessageMeta{Usage: usage}); err != nil {
		t.Fatalf("StageMessage(assistant) error = %v", err)
	}
	if err := store.CommitTurn(); err != nil {
		t.Fatalf("CommitTurn() error = %v", err)
	}
}

func TestShouldReportZeroTotalsWhenSessionIsEmpty(t *testing.T) {
	store, err := CreateStore(t.TempDir(), "/work/proj", testOptions())
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	defer func() { _ = store.Close() }()

	if got := store.UsageTotals(); got != (UsageTotals{}) {
		t.Fatalf("UsageTotals() = %+v, want zero", got)
	}
}

func TestShouldSumSessionUsageAndTurnCountAcrossTurns(t *testing.T) {
	store, err := CreateStore(t.TempDir(), "/work/proj", testOptions())
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	defer func() { _ = store.Close() }()

	usageTurn(t, store, &protocol.Usage{
		Input: 100, Output: 20, CacheRead: 7, CacheWrite: 3, TotalTokens: 130,
		Cost: &protocol.Cost{Input: 1.5, Output: 0.25, Total: 1.75},
	})
	usageTurn(t, store, &protocol.Usage{
		Input: 300, Output: 40, CacheRead: 13, CacheWrite: 9, TotalTokens: 362,
		Cost: &protocol.Cost{Input: 2, Output: 0.5, Total: 2.5},
	})

	got := store.UsageTotals()
	want := UsageTotals{
		Session: protocol.Usage{
			Input: 400, Output: 60, CacheRead: 20, CacheWrite: 12, TotalTokens: 492,
			Cost: &protocol.Cost{Input: 3.5, Output: 0.75, Total: 4.25},
		},
		ContextUsed: 322,
		Turns:       2,
	}
	if got.Session.Input != want.Session.Input ||
		got.Session.Output != want.Session.Output ||
		got.Session.CacheRead != want.Session.CacheRead ||
		got.Session.CacheWrite != want.Session.CacheWrite ||
		got.Session.TotalTokens != want.Session.TotalTokens ||
		got.ContextUsed != want.ContextUsed || got.Turns != want.Turns {
		t.Fatalf("UsageTotals() = %+v, want %+v", got, want)
	}
	if got.Session.Cost == nil || *got.Session.Cost != *want.Session.Cost {
		t.Fatalf("cost = %+v, want %+v", got.Session.Cost, want.Session.Cost)
	}
}

func TestShouldKeepSpendWhenCompactionSupersedesEntries(t *testing.T) {
	store, err := CreateStore(t.TempDir(), "/work/proj", testOptions())
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	defer func() { _ = store.Close() }()
	long := strings.Repeat("a", 4000)
	for _, text := range []string{long, long, "tail"} {
		message := protocol.Message{Role: protocol.RoleUser, Text: text}
		if _, err := store.AppendMessage(&message, &MessageMeta{}); err != nil {
			t.Fatalf("AppendMessage() error = %v", err)
		}
	}
	usageTurn(t, store, &protocol.Usage{Input: 10, Output: 2, TotalTokens: 12})

	if _, err := store.Compact(context.Background(), 4, &fixedSummarizer{text: "summary"}); err != nil {
		t.Fatalf("Compact() error = %v", err)
	}

	got := store.UsageTotals()
	if got.Session.Input != 10 || got.Session.Output != 2 || got.Session.TotalTokens != 12 {
		t.Fatalf("session usage after compaction = %+v, want 10/2/12 kept", got.Session)
	}
	if got.Turns != 4 {
		t.Fatalf("turns after compaction = %d, want 4 kept", got.Turns)
	}
}

func TestShouldResetContextUsageWhenCompactionSupersedesItsSource(t *testing.T) {
	store, err := CreateStore(t.TempDir(), "/work/proj", testOptions())
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	defer func() { _ = store.Close() }()
	usageTurn(t, store, &protocol.Usage{Input: 500, Output: 10, CacheRead: 100})
	long := strings.Repeat("a", 4000)
	for _, text := range []string{long, long} {
		message := protocol.Message{Role: protocol.RoleUser, Text: text}
		if _, err := store.AppendMessage(&message, &MessageMeta{}); err != nil {
			t.Fatalf("AppendMessage() error = %v", err)
		}
	}

	if _, err := store.Compact(context.Background(), 1, &fixedSummarizer{text: "summary"}); err != nil {
		t.Fatalf("Compact() error = %v", err)
	}

	if got := store.UsageTotals().ContextUsed; got != 0 {
		t.Fatalf("ContextUsed after compaction = %d, want 0 reset", got)
	}
}

func TestShouldCountStagedUsageWithoutCountingStagedContext(t *testing.T) {
	store, err := CreateStore(t.TempDir(), "/work/proj", testOptions())
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	defer func() { _ = store.Close() }()
	mapMessage := protocol.Message{Role: protocol.RoleUser, Text: "ask"}
	if _, err := store.StageMessage(&mapMessage, &MessageMeta{}); err != nil {
		t.Fatalf("StageMessage(user) error = %v", err)
	}
	assistant := protocol.Message{Role: protocol.RoleAssistant, Text: "answer"}
	if _, err := store.StageMessage(&assistant, &MessageMeta{Usage: &protocol.Usage{Input: 40, Output: 6, TotalTokens: 46}}); err != nil {
		t.Fatalf("StageMessage(assistant) error = %v", err)
	}

	got := store.UsageTotals()
	if got.Session.Input != 40 || got.Session.Output != 6 || got.Turns != 1 {
		t.Fatalf("staged UsageTotals() = %+v, want session 40/6 and 1 turn", got)
	}
	if got.ContextUsed != 40 {
		t.Fatalf("ContextUsed with staged rows = %d, want 40", got.ContextUsed)
	}
}

func TestShouldPersistSessionUsageAcrossReopen(t *testing.T) {
	root := t.TempDir()
	store, err := CreateStore(root, "/work/proj", testOptions())
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	id := store.ID()
	usageTurn(t, store, &protocol.Usage{
		Input: 70, Output: 8, CacheRead: 5, TotalTokens: 83,
		Cost: &protocol.Cost{Total: 0.4},
	})
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := OpenStore(root, id, testOptions())
	if err != nil {
		t.Fatalf("OpenStore() error = %v", err)
	}
	defer func() { _ = reopened.Close() }()

	got := reopened.UsageTotals()
	if got.Session.Input != 70 || got.Session.Output != 8 || got.Session.CacheRead != 5 || got.Turns != 1 {
		t.Fatalf("reopened UsageTotals() = %+v, want the spend and turn preserved", got)
	}
	if got.Session.Cost == nil || got.Session.Cost.Total != 0.4 {
		t.Fatalf("reopened cost = %+v, want 0.4", got.Session.Cost)
	}
	if got.ContextUsed != 75 {
		t.Fatalf("reopened ContextUsed = %d, want 75", got.ContextUsed)
	}
}

func TestShouldGiveAForkTheSpendUpToTheForkPoint(t *testing.T) {
	store, err := CreateStore(t.TempDir(), "/work/proj", testOptions())
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	defer func() { _ = store.Close() }()
	first, err := store.AppendMessage(ptrMessage(userMessage("one")), &MessageMeta{})
	if err != nil {
		t.Fatalf("AppendMessage(first) error = %v", err)
	}
	usageTurn(t, store, &protocol.Usage{Input: 10, Output: 2, TotalTokens: 12})
	if _, err := store.AppendMessage(ptrMessage(assistantMessage("after")), &MessageMeta{
		Usage: &protocol.Usage{Input: 50, Output: 5, TotalTokens: 55},
	}); err != nil {
		t.Fatalf("AppendMessage(after) error = %v", err)
	}

	fork, err := store.Fork(first.ID)
	if err != nil {
		t.Fatalf("Fork() error = %v", err)
	}
	defer func() { _ = fork.Close() }()

	got := fork.UsageTotals()
	if got.Session.Input != 0 || got.Session.Output != 0 || got.Turns != 1 {
		t.Fatalf("fork UsageTotals() = %+v, want the copied user turn with no spend", got)
	}
}

func TestShouldCountFreshContextUsageAfterCompactionWhenNewTurnArrives(t *testing.T) {
	store, err := CreateStore(t.TempDir(), "/work/proj", testOptions())
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	defer func() { _ = store.Close() }()
	usageTurn(t, store, &protocol.Usage{Input: 500, Output: 10, CacheRead: 100})
	long := strings.Repeat("a", 4000)
	for _, text := range []string{long, long} {
		message := protocol.Message{Role: protocol.RoleUser, Text: text}
		if _, err := store.AppendMessage(&message, &MessageMeta{}); err != nil {
			t.Fatalf("AppendMessage() error = %v", err)
		}
	}
	if _, err := store.Compact(context.Background(), 1, &fixedSummarizer{text: "summary"}); err != nil {
		t.Fatalf("Compact() error = %v", err)
	}
	usageTurn(t, store, &protocol.Usage{Input: 40, Output: 4, CacheRead: 6, TotalTokens: 50})

	got := store.UsageTotals()
	if got.ContextUsed != 46 {
		t.Fatalf("ContextUsed after new turn = %d, want 46", got.ContextUsed)
	}
	if got.Session.Input != 540 {
		t.Fatalf("session input = %d, want 540 (compacted turn kept)", got.Session.Input)
	}
}
