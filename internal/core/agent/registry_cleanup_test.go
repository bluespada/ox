package agent

import (
	"context"
	"testing"
	"time"

	"github.com/bluespada/ox/internal/protocol"
	"github.com/bluespada/ox/internal/transport"
)

func newCleanupTestPool(t *testing.T, sweep, grace time.Duration) (*Registry, *transport.Hub, context.Context) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	ctx := context.Background()
	hub := transport.New()
	t.Cleanup(hub.Close)
	rt := newTestManager()
	t.Cleanup(func() { _ = rt.Close(context.TODO()) })
	pool := newTestRegistryWith(ctx, hub, rt, &RegistryDeps{}, sweep, grace)
	t.Cleanup(pool.Close)
	return pool, hub, ctx
}

func TestShouldCloseIdleAgentWithoutSubscriberAfterGrace(t *testing.T) {
	pool, hub, ctx := newCleanupTestPool(t, time.Hour, time.Minute)
	idle, err := pool.NewAgent(ctx, "", "", t.TempDir(), false, false)
	if err != nil {
		t.Fatalf("NewAgent(idle) error = %v", err)
	}
	watched, err := pool.NewAgent(ctx, "", "", t.TempDir(), false, false)
	if err != nil {
		t.Fatalf("NewAgent(watched) error = %v", err)
	}
	_, cancel := hub.Subscribe(protocol.SubscribeRequest{Channel: protocol.ChannelAgent, SessionID: watched.SessionID})
	defer cancel()

	idleSince := map[string]time.Time{}
	now := time.Now()
	pool.closeIdleAgents(now, idleSince)
	pool.closeIdleAgents(now.Add(pool.idleGrace), idleSince)

	if _, err := pool.Transcript(ctx, idle.SessionID); err == nil {
		t.Fatal("idle session still in pool after grace, want closed")
	}
	if _, err := pool.Transcript(ctx, watched.SessionID); err != nil {
		t.Fatalf("subscribed session closed: %v", err)
	}
}

func TestShouldSweepIdleAgentsInBackground(t *testing.T) {
	pool, _, ctx := newCleanupTestPool(t, 5*time.Millisecond, 10*time.Millisecond)
	ref, err := pool.NewAgent(ctx, "", "", t.TempDir(), false, false)
	if err != nil {
		t.Fatalf("NewAgent() error = %v", err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		if _, err := pool.Transcript(ctx, ref.SessionID); err != nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("sweeper did not close idle agent in background")
		}
		time.Sleep(5 * time.Millisecond)
	}
}
