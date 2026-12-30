package sessions

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestShouldCreateLockFileBesideSessionLogWhenStoreOpens(t *testing.T) {
	root := t.TempDir()
	store, err := CreateStore(root, "/work/proj", testOptions())
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	slug, _ := WorkspaceSlug("/work/proj")
	wantPath := filepath.Join(root, slug, store.ID()+".jsonl")
	if store.Path() != wantPath {
		t.Fatalf("Path() = %q, want %q", store.Path(), wantPath)
	}
	if store.Dir() != filepath.Join(root, slug) {
		t.Fatalf("Dir() = %q, want %q", store.Dir(), filepath.Join(root, slug))
	}
	lockPath := filepath.Join(root, slug, store.ID()+".lock")
	if _, err := os.Stat(lockPath); err != nil {
		t.Fatalf("lock file missing while open: %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	if _, err := os.Stat(lockPath); !os.IsNotExist(err) {
		t.Fatalf("lock file still exists after Close: %v", err)
	}
}

func TestShouldRejectSecondOpenWhenSessionIsLocked(t *testing.T) {
	root := t.TempDir()
	store, err := CreateStore(root, "/work/proj", testOptions())
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	if _, err := OpenStore(root, store.ID(), testOptions()); !errors.Is(err, ErrLocked) {
		t.Fatalf("second OpenStore() error = %v, want ErrLocked", err)
	}
}

func TestShouldAllowOpenOverStaleLockFile(t *testing.T) {
	root := t.TempDir()
	store, err := CreateStore(root, "/work/proj", testOptions())
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	id := store.ID()
	lockPath := filepath.Join(root, filepath.Base(store.Dir()), id+".lock")
	if err := store.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	// A crash leaves the file behind; no flock is held, so the next open wins.
	if err := os.WriteFile(lockPath, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenStore(root, id, testOptions())
	if err != nil {
		t.Fatalf("OpenStore() over stale lock error = %v", err)
	}
	_ = reopened.Close()
}

func TestShouldReportOpenSessionInListAndClearAfterClose(t *testing.T) {
	root := t.TempDir()
	store, err := CreateStore(root, "/work/proj", testOptions())
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	summaries, err := List(root)
	if err != nil || len(summaries) != 1 {
		t.Fatalf("List() = %+v, %v, want one session", summaries, err)
	}
	if !summaries[0].Open {
		t.Fatalf("summary Open = false while the store holds its lock")
	}
	if err := store.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	summaries, err = List(root)
	if err != nil || len(summaries) != 1 {
		t.Fatalf("List() after close = %+v, %v", summaries, err)
	}
	if summaries[0].Open {
		t.Fatalf("summary Open = true after Close")
	}
}

func TestShouldListSessionsFromEveryWorkspaceAndIgnoreLocks(t *testing.T) {
	root := t.TempDir()
	first, err := CreateStore(root, "/work/one", testOptions())
	if err != nil {
		t.Fatalf("CreateStore(one) error = %v", err)
	}
	second, err := CreateStore(root, "/work/two", testOptions())
	if err != nil {
		t.Fatalf("CreateStore(two) error = %v", err)
	}
	summaries, err := List(root)
	if err != nil || len(summaries) != 2 {
		t.Fatalf("List() = %+v, %v, want two sessions", summaries, err)
	}
	if summaries[0].ID != first.ID() || summaries[1].ID != second.ID() {
		t.Fatalf("List() IDs = %q, %q, want %q, %q", summaries[0].ID, summaries[1].ID, first.ID(), second.ID())
	}
	if !summaries[0].Open || !summaries[1].Open {
		t.Fatalf("List() open flags = %+v, want both open", summaries)
	}
	_ = first.Close()
	_ = second.Close()
}

func TestShouldPersistSameConversationThroughOneJSONLFile(t *testing.T) {
	root := t.TempDir()
	store, err := CreateStore(root, "/work/proj", testOptions())
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	if _, err := store.AppendMessage(ptrMessage(userMessage("one")), &MessageMeta{}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AppendMessage(ptrMessage(assistantMessage("two")), &MessageMeta{}); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(store.Path())
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}
	if got := len(splitNonEmptyLines(string(data))); got != 3 {
		t.Fatalf("commit lines = %d, want 3 (create, then one per append)", got)
	}
	reopened, err := OpenStore(root, store.ID(), testOptions())
	if err != nil {
		t.Fatalf("OpenStore() error = %v", err)
	}
	defer func() { _ = reopened.Close() }()
	if got := len(reopened.Transcript()); got != 2 {
		t.Fatalf("Transcript() length = %d, want 2", got)
	}
}

func splitNonEmptyLines(text string) []string {
	var out []string
	start := 0
	for i := 0; i < len(text); i++ {
		if text[i] == 10 {
			if i > start {
				out = append(out, text[start:i])
			}
			start = i + 1
		}
	}
	return out
}
