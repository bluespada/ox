package sessions

import "testing"

func TestStoreShouldPersistParentSessionIDAndReopenIt(t *testing.T) {
	root := t.TempDir()
	store, err := CreateStore(root, "/work/proj", StoreOptions{ParentSessionID: "parent-1"})
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	id := store.ID()
	if got := store.ParentSessionID(); got != "parent-1" {
		t.Fatalf("ParentSessionID() = %q, want parent-1", got)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenStore(root, id, StoreOptions{})
	if err != nil {
		t.Fatalf("OpenStore() error = %v", err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	if got := reopened.ParentSessionID(); got != "parent-1" {
		t.Fatalf("reopened ParentSessionID() = %q, want parent-1", got)
	}
}

func TestStoreShouldDefaultParentSessionIDToEmpty(t *testing.T) {
	store, err := CreateStore(t.TempDir(), "/work/proj", StoreOptions{})
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	if got := store.ParentSessionID(); got != "" {
		t.Fatalf("ParentSessionID() = %q, want empty", got)
	}
}

func TestMemoryStoreShouldKeepParentSessionIDInMemoryOnly(t *testing.T) {
	root := t.TempDir()
	_ = root
	store, err := CreateMemoryStore("/work/proj", StoreOptions{ParentSessionID: "parent-1"})
	if err != nil {
		t.Fatalf("CreateMemoryStore() error = %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	if got := store.ParentSessionID(); got != "parent-1" {
		t.Fatalf("ParentSessionID() = %q, want parent-1", got)
	}
}
