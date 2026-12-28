package sessions

import (
	"testing"

	"github.com/bluespada/ox/internal/protocol"
)

func TestShouldPersistMessageDurationsWhenCommitted(t *testing.T) {
	root := t.TempDir()
	store, err := CreateStore(root, "/work/proj", testOptions())
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	user := userMessage("hi")
	assistant := assistantMessage("done")
	tool := protocol.Message{Role: protocol.RoleTool, ToolCallID: "c1", ToolName: "read", Text: "ok"}
	if _, err := store.StageMessage(&user, &MessageMeta{}); err != nil {
		t.Fatalf("StageMessage(user) error = %v", err)
	}
	if _, err := store.StageMessage(&assistant, &MessageMeta{ThinkingMs: 1200}); err != nil {
		t.Fatalf("StageMessage(assistant) error = %v", err)
	}
	if _, err := store.StageMessage(&tool, &MessageMeta{ToolMs: 700}); err != nil {
		t.Fatalf("StageMessage(tool) error = %v", err)
	}
	if err := store.CommitTurn(); err != nil {
		t.Fatalf("CommitTurn() error = %v", err)
	}
	id := store.ID()
	if err := store.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	reopened, err := OpenStore(root, id, testOptions())
	if err != nil {
		t.Fatalf("OpenStore() error = %v", err)
	}
	defer func() { _ = reopened.Close() }()

	entries := reopened.Entries()

	if len(entries) != 3 {
		t.Fatalf("entries = %d, want 3", len(entries))
	}
	if entries[0].ThinkingMs != 0 || entries[0].ToolMs != 0 || entries[0].TurnMs != 0 {
		t.Errorf("user durations = %d/%d/%d, want 0/0/0", entries[0].ThinkingMs, entries[0].ToolMs, entries[0].TurnMs)
	}
	if entries[1].ThinkingMs != 1200 || entries[1].ToolMs != 0 || entries[1].TurnMs != 0 {
		t.Errorf("assistant durations = %d/%d/%d, want 1200/0/0", entries[1].ThinkingMs, entries[1].ToolMs, entries[1].TurnMs)
	}
	if entries[2].ThinkingMs != 0 || entries[2].ToolMs != 700 || entries[2].TurnMs != 0 {
		t.Errorf("tool durations = %d/%d/%d, want 0/700/0", entries[2].ThinkingMs, entries[2].ToolMs, entries[2].TurnMs)
	}
}

func TestShouldAttachTurnDurationToLastStagedMessageWhenStageTurnDurationCalled(t *testing.T) {
	store, err := CreateStore(t.TempDir(), "/work/proj", testOptions())
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	defer func() { _ = store.Close() }()
	user := userMessage("hi")
	assistant := assistantMessage("done")
	if _, err := store.StageMessage(&user, &MessageMeta{}); err != nil {
		t.Fatalf("StageMessage(user) error = %v", err)
	}
	if _, err := store.StageMessage(&assistant, &MessageMeta{}); err != nil {
		t.Fatalf("StageMessage(assistant) error = %v", err)
	}

	store.StageTurnDuration(4300)

	live := store.LiveEntries()
	if len(live) != 2 {
		t.Fatalf("live entries = %d, want 2", len(live))
	}
	if live[0].TurnMs != 0 || live[1].TurnMs != 4300 {
		t.Errorf("live turn durations = %d/%d, want 0/4300", live[0].TurnMs, live[1].TurnMs)
	}
	if err := store.CommitTurn(); err != nil {
		t.Fatalf("CommitTurn() error = %v", err)
	}
	entries := store.Entries()
	if entries[0].TurnMs != 0 || entries[1].TurnMs != 4300 {
		t.Errorf("committed turn durations = %d/%d, want 0/4300", entries[0].TurnMs, entries[1].TurnMs)
	}
}

func TestShouldIgnoreTurnDurationWhenNoMessageStaged(t *testing.T) {
	store, err := CreateStore(t.TempDir(), "/work/proj", testOptions())
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	defer func() { _ = store.Close() }()

	store.StageTurnDuration(4300)

	if got := len(store.Entries()); got != 0 {
		t.Fatalf("entries after StageTurnDuration with nothing staged = %d, want 0", got)
	}
}
