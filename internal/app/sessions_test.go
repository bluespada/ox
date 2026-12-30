package app

import (
	"context"
	"testing"

	"github.com/bluespada/ox/internal/core/sessions"
	"github.com/bluespada/ox/internal/transport"
)

func TestShouldListStoredSessionsByScopeAndRejectUnknownSession(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	ctx := context.Background()
	cwd := t.TempDir()
	other := t.TempDir()
	hub := transport.New()
	defer hub.Close()
	rt := newRuntimeService()
	defer rt.shutdown()
	pool := newAgentPool(ctx, hub, rt, &Options{})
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

	local, err := pool.Sessions(ctx, ref.SessionID, 0, "", 10)
	if err != nil {
		t.Fatalf("Sessions(tab 0) error = %v", err)
	}
	if len(local) != 1 || local[0].ID != sameID {
		t.Fatalf("Sessions(tab 0) = %+v, want only %q", local, sameID)
	}
	if local[0].Age == "" {
		t.Fatalf("Sessions(tab 0) age = %q, want a rendered age", local[0].Age)
	}

	all, err := pool.Sessions(ctx, ref.SessionID, 1, "", 10)
	if err != nil {
		t.Fatalf("Sessions(tab 1) error = %v", err)
	}
	ids := map[string]bool{}
	for _, row := range all {
		ids[row.ID] = true
	}
	if !ids[sameID] || !ids[otherID] {
		t.Fatalf("Sessions(tab 1) = %+v, want both %q and %q", all, sameID, otherID)
	}

	if _, err := pool.Sessions(ctx, "missing", 1, "", 10); err == nil {
		t.Fatal("Sessions(unknown session) error = nil, want error")
	}
}
