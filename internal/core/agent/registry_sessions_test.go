package agent

import (
	"context"
	"testing"
	"time"

	"github.com/bluespada/ox/internal/core/sessions"
	"github.com/bluespada/ox/internal/protocol"
	"github.com/bluespada/ox/internal/transport"
)

func TestShouldListEveryStoredSessionForThePickerAndRejectUnknownSession(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	ctx := context.Background()
	cwd := t.TempDir()
	other := t.TempDir()
	hub := transport.New()
	defer hub.Close()
	rt := newTestManager()
	defer func() { _ = rt.Close(context.TODO()) }()
	pool := newTestRegistryPool(ctx, hub, rt, &RegistryDeps{})
	defer pool.Close()

	root, err := sessions.DefaultRoot()
	if err != nil {
		t.Fatal(err)
	}
	mine, err := sessions.CreateStore(root, cwd, sessions.StoreOptions{})
	if err != nil {
		t.Fatal(err)
	}
	sameID := mine.ID()
	if err := mine.Close(); err != nil {
		t.Fatal(err)
	}
	theirs, err := sessions.CreateStore(root, other, sessions.StoreOptions{})
	if err != nil {
		t.Fatal(err)
	}
	otherID := theirs.ID()
	if err := theirs.Close(); err != nil {
		t.Fatal(err)
	}

	ref, err := pool.NewAgent(ctx, "", "", cwd, false, false)
	if err != nil {
		t.Fatalf("NewAgent() error = %v", err)
	}

	all, err := pool.Sessions(ctx, ref.SessionID)
	if err != nil {
		t.Fatalf("Sessions() error = %v", err)
	}
	ids := map[string]string{}
	for _, row := range all {
		ids[row.ID] = row.Age
	}
	if _, ok := ids[sameID]; !ok {
		t.Fatalf("Sessions() = %+v, want %q", all, sameID)
	}
	if _, ok := ids[otherID]; !ok {
		t.Fatalf("Sessions() = %+v, want %q", all, otherID)
	}
	if ids[sameID] == "" {
		t.Fatalf("Sessions() age for %q is empty, want a rendered age", sameID)
	}

	if _, err := pool.Sessions(ctx, "missing"); err == nil {
		t.Fatal("Sessions(unknown session) error = nil, want error")
	}
}

func TestShouldReflectANewSessionInTheCatalogWithoutRescanning(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	ctx := context.Background()
	cwd := t.TempDir()
	hub := transport.New()
	defer hub.Close()
	rt := newTestManager()
	defer func() { _ = rt.Close(context.TODO()) }()
	pool := newTestRegistryPool(ctx, hub, rt, &RegistryDeps{})
	defer pool.Close()

	ref, err := pool.NewAgent(ctx, "", "", cwd, false, false)
	if err != nil {
		t.Fatalf("NewAgent() error = %v", err)
	}
	if _, err := pool.Sessions(ctx, ref.SessionID); err != nil {
		t.Fatalf("Sessions() error = %v", err)
	}
	root, err := sessions.DefaultRoot()
	if err != nil {
		t.Fatal(err)
	}
	store, err := sessions.CreateStore(root, cwd, sessions.StoreOptions{})
	if err != nil {
		t.Fatal(err)
	}
	newID := store.ID()
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		all, err := pool.Sessions(ctx, ref.SessionID)
		if err == nil && hasSession(all, newID) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("Sessions() = %+v, want the new session %q picked up by the watcher", all, newID)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func hasSession(all []protocol.SessionSummary, id string) bool {
	for i := range all {
		if all[i].ID == id {
			return true
		}
	}
	return false
}
