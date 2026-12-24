package sessions

import (
	"context"
	"errors"
	"testing"
)

func TestShouldReturnEmptyAgentIDWhenNeverRecorded(t *testing.T) {
	store, err := CreateStore(t.TempDir(), "/work/proj", testOptions())
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	defer func() { _ = store.Close() }()

	if got := store.AgentID(); got != "" {
		t.Errorf("AgentID() = %q, want empty", got)
	}
}

func TestShouldPersistAgentIDWhenSet(t *testing.T) {
	root := t.TempDir()
	store, err := CreateStore(root, "/work/proj", testOptions())
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	if err := store.SetAgentID("0193a7b2-0000-7000-8000-000000000001"); err != nil {
		t.Fatalf("SetAgentID() error = %v", err)
	}
	if got := store.AgentID(); got != "0193a7b2-0000-7000-8000-000000000001" {
		t.Fatalf("AgentID() = %q, want the recorded ID", got)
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
	if got := reopened.AgentID(); got != "0193a7b2-0000-7000-8000-000000000001" {
		t.Errorf("AgentID() after reopen = %q, want the recorded ID", got)
	}
}

func TestShouldClearAgentIDWhenSetToEmpty(t *testing.T) {
	root := t.TempDir()
	store, err := CreateStore(root, "/work/proj", testOptions())
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	if err := store.SetAgentID("0193a7b2-0000-7000-8000-000000000001"); err != nil {
		t.Fatalf("SetAgentID() error = %v", err)
	}
	if err := store.SetAgentID(""); err != nil {
		t.Fatalf("SetAgentID(empty) error = %v", err)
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
	if got := reopened.AgentID(); got != "" {
		t.Errorf("AgentID() after clear = %q, want empty", got)
	}
}

func TestShouldTrimAgentIDWhenSet(t *testing.T) {
	store, err := CreateStore(t.TempDir(), "/work/proj", testOptions())
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	defer func() { _ = store.Close() }()

	if err := store.SetAgentID("  abc-123  "); err != nil {
		t.Fatalf("SetAgentID() error = %v", err)
	}
	if got := store.AgentID(); got != "abc-123" {
		t.Errorf("AgentID() = %q, want trimmed abc-123", got)
	}
}

func TestShouldRefuseAgentIDWhenStoreIsReadOnly(t *testing.T) {
	root := t.TempDir()
	store, err := CreateStore(root, "/work/proj", testOptions())
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	if err := store.SetAgentID("abc-123"); err != nil {
		t.Fatalf("SetAgentID() error = %v", err)
	}
	id := store.ID()
	if err := store.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	readOnly, err := OpenStore(root, id, StoreOptions{ReadOnly: true})
	if err != nil {
		t.Fatalf("OpenStore(ReadOnly) error = %v", err)
	}
	defer func() { _ = readOnly.Close() }()

	if err := readOnly.SetAgentID("other"); !errors.Is(err, ErrReadOnly) {
		t.Fatalf("SetAgentID() error = %v, want ErrReadOnly", err)
	}
	if got := readOnly.AgentID(); got != "abc-123" {
		t.Errorf("AgentID() = %q, want the persisted abc-123", got)
	}
}

func TestShouldLeaveAgentIDWhenSetSessionSettingsRuns(t *testing.T) {
	store, err := CreateStore(t.TempDir(), "/work/proj", testOptions())
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	defer func() { _ = store.Close() }()
	if err := store.SetAgentID("abc-123"); err != nil {
		t.Fatalf("SetAgentID() error = %v", err)
	}

	if err := store.SetSessionSettings("acme/fast", "high"); err != nil {
		t.Fatalf("SetSessionSettings() error = %v", err)
	}
	if got := store.AgentID(); got != "abc-123" {
		t.Errorf("AgentID() = %q, want abc-123 preserved across a settings write", got)
	}
	_, err = store.Session().Snapshot(context.Background(), sessionMetaDefinition, DocAddress{Kind: sessionMetaKind, Scope: DocumentScope{Kind: "session"}})
	if err != nil {
		t.Fatalf("Snapshot() error = %v", err)
	}
}
