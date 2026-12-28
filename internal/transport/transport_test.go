package transport

import (
	"context"
	"testing"
	"time"

	"github.com/bluespada/ox/internal/network"
	"github.com/bluespada/ox/internal/network/ipc"
	"github.com/bluespada/ox/internal/protocol"
	"github.com/bluespada/ox/internal/util/resolve"
)

func TestShouldReplayEventsAfterFromSeqForMatchingScope(t *testing.T) {
	hub := New()
	hub.Publish(&protocol.Envelope{Channel: protocol.ChannelAgent, SessionID: "s1", Topic: "first"})
	hub.Publish(&protocol.Envelope{Channel: protocol.ChannelAgent, SessionID: "s2", Topic: "other"})
	hub.Publish(&protocol.Envelope{Channel: protocol.ChannelAgent, SessionID: "s1", Topic: "second"})

	ch, cancel := hub.Subscribe(protocol.SubscribeRequest{Channel: protocol.ChannelAgent, SessionID: "s1", FromSeq: 1})
	defer cancel()
	select {
	case ev := <-ch:
		if ev.Topic != "second" || ev.Seq != 3 {
			t.Fatalf("replayed event = %+v, want topic second seq 3", ev)
		}
	case <-time.After(time.Second):
		t.Fatal("no replayed event for session s1")
	}
}

func TestShouldDropSlowSubscriberWithoutBlockingPublish(t *testing.T) {
	hub := New()
	_, cancel := hub.Subscribe(protocol.SubscribeRequest{Channel: protocol.ChannelTheme})
	defer cancel()
	for i := 0; i < SubscriberBuffer+10; i++ {
		hub.Publish(&protocol.Envelope{Channel: protocol.ChannelTheme, Revision: uint64(i + 1)})
	}
	if got := hub.Publish(&protocol.Envelope{Channel: protocol.ChannelTheme}); got != uint64(SubscriberBuffer+11) {
		t.Fatalf("Publish seq = %d, want %d", got, SubscriberBuffer+11)
	}
}

func TestShouldStreamEventsOverMemoryConnection(t *testing.T) {
	hub := New()
	networkMem := network.NewMemory()
	listener, err := networkMem.Listen("memory-test")
	if err != nil {
		t.Fatalf("Listen() error = %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = Serve(ctx, listener, hub) }()

	conn, err := networkMem.Dial(ctx, "memory-test")
	if err != nil {
		t.Fatalf("Dial() error = %v", err)
	}
	client := NewClient(conn)
	defer client.Close()
	sub, err := client.Subscribe(ctx, protocol.SubscribeRequest{Channel: protocol.ChannelAgent, SessionID: "s1"})
	if err != nil {
		t.Fatalf("Subscribe() error = %v", err)
	}
	defer sub.Cancel()
	if _, err := client.Publish(ctx, &protocol.Envelope{Channel: protocol.ChannelAgent, SessionID: "s1", Topic: "hello"}); err != nil {
		t.Fatalf("Publish() error = %v", err)
	}
	select {
	case ev := <-sub.C:
		if ev.Topic != "hello" || ev.SessionID != "s1" {
			t.Fatalf("event = %+v, want hello for s1", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no event received over memory connection")
	}
}

func TestShouldStreamEventsOverIPCSocket(t *testing.T) {
	hub := New()
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	resolver, err := resolve.New(t.TempDir())
	if err != nil {
		t.Fatalf("resolve.New() error = %v", err)
	}
	tr := ipc.New(resolver)
	listener, err := tr.Listen("")
	if err != nil {
		t.Fatalf("Listen() error = %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = Serve(ctx, listener, hub) }()

	conn, err := tr.Dial(ctx, "")
	if err != nil {
		t.Fatalf("Dial() error = %v", err)
	}
	client := NewClient(conn)
	defer client.Close()
	if _, err := client.Publish(ctx, &protocol.Envelope{Channel: protocol.ChannelTheme, Topic: "theme.switched"}); err != nil {
		t.Fatalf("Publish() error = %v", err)
	}
	sub, err := client.Subscribe(ctx, protocol.SubscribeRequest{Channel: protocol.ChannelTheme, FromSeq: 0})
	if err != nil {
		t.Fatalf("Subscribe() error = %v", err)
	}
	defer sub.Cancel()
	select {
	case ev := <-sub.C:
		if ev.Topic != "theme.switched" {
			t.Fatalf("event = %+v, want theme.switched", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no event received over IPC connection")
	}
}
