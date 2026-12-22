package sessions

import (
	"testing"

	"github.com/bluespada/ox/internal/schema/transport"
)

func TestShouldPersistCostWhenAppendingMessageWithUsage(t *testing.T) {
	root := t.TempDir()
	store, err := CreateStore(root, "/work/proj", testOptions())
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	id := store.ID()
	usage := &transport.Usage{
		Input:       1000,
		Output:      200,
		TotalTokens: 1200,
		Cost:        &transport.Cost{Input: 0.003, Output: 0.003, Total: 0.006},
	}
	if _, err := store.AppendMessage(ptrMessage(assistantMessage("two")), MessageMeta{Model: "m", Usage: usage}); err != nil {
		t.Fatalf("AppendMessage() error = %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}

	reopened, err := OpenStore(root, id, testOptions())
	if err != nil {
		t.Fatalf("OpenStore() error = %v", err)
	}
	defer func() { _ = reopened.Close() }()

	entries := reopened.Entries()
	if len(entries) != 1 || entries[0].Usage == nil || entries[0].Usage.Cost == nil {
		t.Fatalf("entries = %+v, want usage with cost", entries)
	}
	want := transport.Cost{Input: 0.003, Output: 0.003, Total: 0.006}
	if got := *entries[0].Usage.Cost; got != want {
		t.Errorf("cost = %+v, want %+v", got, want)
	}
}

func TestShouldNotAliasCallerCostWhenStagingMessage(t *testing.T) {
	root := t.TempDir()
	store, err := CreateStore(root, "/work/proj", testOptions())
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	defer func() { _ = store.Close() }()

	cost := &transport.Cost{Total: 1}
	usage := &transport.Usage{Input: 1, Cost: cost}
	entry, err := store.StageMessage(ptrMessage(assistantMessage("two")), MessageMeta{Usage: usage})
	if err != nil {
		t.Fatalf("StageMessage() error = %v", err)
	}
	cost.Total = 2
	if entry.Usage.Cost == nil || entry.Usage.Cost.Total != 1 {
		t.Errorf("returned cost = %+v, want total 1", entry.Usage.Cost)
	}
}
