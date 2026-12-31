package agent

import (
	"context"
	"testing"
	"time"

	"github.com/bluespada/ox/internal/protocol"
	"github.com/bluespada/ox/internal/transport"
)

func TestShouldPublishSessionLifecycleOnItsChannel(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	ctx := context.Background()
	hub := transport.New()
	defer hub.Close()
	rt := newTestManager()
	defer func() { _ = rt.Close(context.TODO()) }()
	pool := newTestRegistryPool(ctx, hub, rt, &RegistryDeps{})
	defer pool.Close()
	stream, unsubscribe := hub.Subscribe(protocol.SubscribeRequest{Channel: protocol.ChannelAgent})
	defer unsubscribe()

	ref, err := pool.NewAgent(ctx, "", "", t.TempDir(), false, false)
	if err != nil {
		t.Fatalf("NewAgent() error = %v", err)
	}
	select {
	case ev := <-stream:
		if ev.Topic != protocol.TopicSessionStart || ev.SessionID != ref.SessionID {
			t.Fatalf("event = %+v, want %q for %s", ev, protocol.TopicSessionStart, ref.SessionID)
		}
	case <-time.After(time.Second):
		t.Fatal("NewAgent() published no session start event")
	}

	pool.Close()
	select {
	case ev := <-stream:
		if ev.Topic != protocol.TopicSessionEnd || ev.SessionID != ref.SessionID {
			t.Fatalf("event = %+v, want %q for %s", ev, protocol.TopicSessionEnd, ref.SessionID)
		}
	case <-time.After(time.Second):
		t.Fatal("Close() published no session end event")
	}
}

func TestShouldCancelTheSessionTurnThroughThePool(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	ctx := context.Background()
	hub := transport.New()
	defer hub.Close()
	rt := newTestManager()
	defer func() { _ = rt.Close(context.TODO()) }()
	pool := newTestRegistryPool(ctx, hub, rt, &RegistryDeps{})
	defer pool.Close()
	ref, err := pool.NewAgent(ctx, "", "", t.TempDir(), false, false)
	if err != nil {
		t.Fatalf("NewAgent() error = %v", err)
	}
	if err := pool.Cancel(ctx, ref.SessionID); err != nil {
		t.Fatalf("Cancel(live session) error = %v", err)
	}
	if err := pool.Cancel(ctx, "missing"); err == nil {
		t.Fatal("Cancel(unknown session) error = nil, want an error")
	}
}
