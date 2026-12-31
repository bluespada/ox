package agent

import (
	"context"
	"testing"

	"github.com/bluespada/ox/internal/core/sessions"
	"github.com/bluespada/ox/internal/protocol"
	"github.com/bluespada/ox/internal/transport"
)

func newSpawnTestPool(t *testing.T) (*Registry, *transport.Hub) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	hub := transport.New()
	t.Cleanup(hub.Close)
	rt := newTestManager()
	t.Cleanup(func() { _ = rt.Close(context.TODO()) })
	pool := newTestRegistryPool(context.Background(), hub, rt, &RegistryDeps{})
	t.Cleanup(pool.Close)
	return pool, hub
}

func TestShouldSpawnEphemeralChildUnderParentSession(t *testing.T) {
	pool, hub := newSpawnTestPool(t)
	ctx := context.Background()
	parent, err := pool.NewAgent(ctx, "", "", t.TempDir(), false, false)
	if err != nil {
		t.Fatalf("NewAgent(parent) error = %v", err)
	}

	child, err := pool.Spawn(ctx, parent.SessionID, true, "")
	if err != nil {
		t.Fatalf("Spawn() error = %v", err)
	}
	if child.SessionID == "" || child.SessionID == parent.SessionID {
		t.Fatalf("child session = %q, want a fresh id", child.SessionID)
	}
	if got := hub.Subscribers(protocol.ChannelAgent, child.SessionID); got != 0 {
		t.Fatalf("spawn must not pre-subscribe, got %d subscribers", got)
	}
	svc := pool.agents[child.SessionID]
	if svc == nil {
		t.Fatalf("spawned child %q not live in the pool", child.SessionID)
	}
	store, err := svc.sessions.Ensure()
	if err != nil {
		t.Fatalf("Ensure() error = %v", err)
	}
	if got := store.ParentSessionID(); got != parent.SessionID {
		t.Fatalf("child ParentSessionID() = %q, want %q", got, parent.SessionID)
	}
	root, err := sessions.DefaultRoot()
	if err != nil {
		t.Fatal(err)
	}
	if rows, err := sessions.List(root); err != nil || len(rows) != 0 {
		t.Fatalf("sessions on disk = %d (err %v), want none for an ephemeral child", len(rows), err)
	}
}

func TestShouldRejectSpawnWithoutLiveParent(t *testing.T) {
	pool, _ := newSpawnTestPool(t)

	_, err := pool.Spawn(context.Background(), "no-such-parent", true, "")

	if err == nil {
		t.Fatal("Spawn(unknown parent) error = nil, want error")
	}
}

func TestShouldCloseASpawnedChildAndReleaseItsSession(t *testing.T) {
	pool, hub := newSpawnTestPool(t)
	ctx := context.Background()
	parent, err := pool.NewAgent(ctx, "", "", t.TempDir(), false, false)
	if err != nil {
		t.Fatalf("NewAgent(parent) error = %v", err)
	}
	child, err := pool.Spawn(ctx, parent.SessionID, true, "")
	if err != nil {
		t.Fatalf("Spawn() error = %v", err)
	}

	if err := pool.CloseAgent(ctx, child.SessionID); err != nil {
		t.Fatalf("CloseAgent() error = %v", err)
	}

	if pool.agents[child.SessionID] != nil {
		t.Fatalf("child %q still live after CloseAgent", child.SessionID)
	}
	if hub.Subscribers(protocol.ChannelAgent, child.SessionID) != 0 {
		t.Fatal("CloseAgent left subscribers on the child channel")
	}
	if err := pool.CloseAgent(ctx, child.SessionID); err == nil {
		t.Fatal("second CloseAgent error = nil, want unknown session")
	}
}

func TestShouldPersistTheParentIDOfADurableSpawnedChild(t *testing.T) {
	pool, _ := newSpawnTestPool(t)
	ctx := context.Background()
	parent, err := pool.NewAgent(ctx, "", "", t.TempDir(), false, false)
	if err != nil {
		t.Fatalf("NewAgent(parent) error = %v", err)
	}

	child, err := pool.Spawn(ctx, parent.SessionID, false, "")
	if err != nil {
		t.Fatalf("Spawn(durable) error = %v", err)
	}
	svc := pool.agents[child.SessionID]
	store, err := svc.sessions.Ensure()
	if err != nil {
		t.Fatalf("Ensure() error = %v", err)
	}
	if got := store.ParentSessionID(); got != parent.SessionID {
		t.Fatalf("child ParentSessionID() = %q, want %q", got, parent.SessionID)
	}
	root, err := sessions.DefaultRoot()
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := sessions.OpenStore(root, child.SessionID, sessions.StoreOptions{})
	if err != nil {
		t.Fatalf("OpenStore(child) error = %v", err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	if got := reopened.ParentSessionID(); got != parent.SessionID {
		t.Fatalf("reopened ParentSessionID() = %q, want %q", got, parent.SessionID)
	}
}
