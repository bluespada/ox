package sessions

import (
	"testing"
	"time"
)

func createForCatalog(t *testing.T, root, cwd string, at time.Time, randByte byte, messages ...string) *Store {
	t.Helper()
	store, err := CreateStore(root, cwd, StoreOptions{
		Clock: func() time.Time { return at },
		Rand:  &constRand{b: randByte},
	})
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	for _, text := range messages {
		if _, err := store.AppendMessage(ptrMessage(userMessage(text)), &MessageMeta{}); err != nil {
			t.Fatalf("AppendMessage(%q) error = %v", text, err)
		}
	}
	return store
}

type constRand struct{ b byte }

func (r *constRand) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = r.b
	}
	return len(p), nil
}

func TestShouldSearchSessionsNewestFirstAndFilterByQuery(t *testing.T) {
	root := t.TempDir()
	base := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	older := createForCatalog(t, root, "/work/one", base, 1, "fix the parser")
	newer := createForCatalog(t, root, "/work/two", base.Add(time.Hour), 2, "resume me later")

	got, err := Search(SessionQuery{Root: root})
	if err != nil {
		t.Fatalf("Search() error = %v", err)
	}
	if len(got) != 2 || got[0].ID != newer.ID() || got[1].ID != older.ID() {
		t.Fatalf("Search() = %+v, want newest %s first", got, newer.ID())
	}
	if got[1].Preview != "fix the parser" || got[1].CWD != "/work/one" {
		t.Fatalf("older summary = %+v, want preview and cwd", got[1])
	}

	byQuery, err := Search(SessionQuery{Root: root, Query: "PARSER"})
	if err != nil || len(byQuery) != 1 || byQuery[0].ID != older.ID() {
		t.Fatalf("Search(parser) = %+v, %v, want only the parser session", byQuery, err)
	}
	byWorkspace, err := Search(SessionQuery{Root: root, CWD: "/work/two"})
	if err != nil || len(byWorkspace) != 1 || byWorkspace[0].ID != newer.ID() {
		t.Fatalf("Search(cwd) = %+v, %v, want only the workspace session", byWorkspace, err)
	}
	limited, err := Search(SessionQuery{Root: root, Limit: 1})
	if err != nil || len(limited) != 1 || limited[0].ID != newer.ID() {
		t.Fatalf("Search(limit) = %+v, %v, want newest only", limited, err)
	}
	if none, err := Search(SessionQuery{Root: root, Query: "nothing"}); err != nil || len(none) != 0 {
		t.Fatalf("Search(miss) = %+v, %v, want none", none, err)
	}
}

func TestShouldOrderByLastActivityWhenEntriesAreNewerThanCreation(t *testing.T) {
	root := t.TempDir()
	base := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	now := base
	first, err := CreateStore(root, "/work/one", StoreOptions{
		Clock: func() time.Time { return now },
		Rand:  &constRand{b: 1},
	})
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	t.Cleanup(func() { _ = first.Close() })
	now = base.Add(2 * time.Hour)
	if _, err := first.AppendMessage(ptrMessage(userMessage("late follow-up")), &MessageMeta{}); err != nil {
		t.Fatal(err)
	}
	createForCatalog(t, root, "/work/two", base.Add(time.Hour), 2, "early")

	got, err := Search(SessionQuery{Root: root})
	if err != nil {
		t.Fatalf("Search() error = %v", err)
	}
	if len(got) != 2 || got[0].ID != first.ID() {
		t.Fatalf("Search() = %+v, want the session with the newest entry first", got)
	}
}
