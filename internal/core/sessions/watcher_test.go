package sessions

import (
	"os"
	"testing"
	"time"
)

func summariesOf(c *Catalog) []Summary {
	list, _ := c.Summaries()
	return list
}

func waitCatalog(t *testing.T, c *Catalog, want string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		summaries := summariesOf(c)
		for i := range summaries {
			if summaries[i].ID == want {
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("Summaries() missed session %q: %+v", want, summariesOf(c))
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestShouldPickUpANewSessionInTheCatalog(t *testing.T) {
	root := t.TempDir()
	catalog, err := OpenCatalog(root)
	if err != nil {
		t.Fatalf("OpenCatalog() error = %v", err)
	}
	defer catalog.Close()

	at := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	store, err := CreateStore(root, "/work/one", StoreOptions{Clock: func() time.Time { return at }, Rand: &constRand{b: 1}})
	if err != nil {
		t.Fatal(err)
	}
	id := store.ID()
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	waitCatalog(t, catalog, id)
}

func TestShouldReportAnEditToTheCachedSession(t *testing.T) {
	root := t.TempDir()
	at := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	store, err := CreateStore(root, "/work/one", StoreOptions{Clock: func() time.Time { return at }, Rand: &constRand{b: 1}})
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := OpenCatalog(root)
	if err != nil {
		t.Fatal(err)
	}
	defer catalog.Close()
	before := summariesOf(catalog)
	if len(before) != 1 || before[0].Turns != 0 {
		t.Fatalf("Summaries() = %+v, want one session with no turns", before)
	}

	if _, err := store.AppendMessage(ptrMessage(userMessage("fix the parser")), &MessageMeta{}); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		for _, summary := range summariesOf(catalog) {
			if summary.Turns == 1 && summary.Title == "fix the parser" {
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("Summaries() = %+v, want the appended turn and title", summariesOf(catalog))
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestShouldDropADeletedSessionFromTheCatalog(t *testing.T) {
	root := t.TempDir()
	at := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	store, err := CreateStore(root, "/work/one", StoreOptions{Clock: func() time.Time { return at }, Rand: &constRand{b: 1}})
	if err != nil {
		t.Fatal(err)
	}
	id := store.ID()
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	catalog, err := OpenCatalog(root)
	if err != nil {
		t.Fatal(err)
	}
	defer catalog.Close()
	if len(summariesOf(catalog)) != 1 {
		t.Fatalf("Summaries() = %+v, want the session initially", summariesOf(catalog))
	}
	matches := listSessionFiles(root)
	if len(matches) != 1 {
		t.Fatalf("listSessionFiles() = %v, want one session file", matches)
	}
	if err := os.RemoveAll(matches[0]); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		found := false
		for _, summary := range summariesOf(catalog) {
			if summary.ID == id {
				found = true
			}
		}
		if !found {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("Summaries() still has %q after its file was removed", id)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
