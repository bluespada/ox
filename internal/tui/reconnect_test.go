package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/bluespada/ox/internal/network"
	"github.com/bluespada/ox/internal/protocol"
	"github.com/bluespada/ox/internal/transport"
)

func startTestServer(t *testing.T) (*network.Memory, *transport.Hub) {
	t.Helper()
	mem := network.NewMemory()
	listener, err := mem.Listen("ox")
	if err != nil {
		t.Fatal(err)
	}
	hub := transport.New()
	server, err := transport.NewServer(listener, hub)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	go func() { _ = server.Serve(ctx) }()
	t.Cleanup(func() {
		cancel()
		_ = server.Shutdown(nil)
		hub.Close()
		mem.Close()
	})
	return mem, hub
}

func testDialer(mem *network.Memory) func(context.Context) (*transport.Client, error) {
	return func(ctx context.Context) (*transport.Client, error) {
		conn, err := mem.Dial(ctx, "ox")
		if err != nil {
			return nil, err
		}
		return transport.NewClient(conn), nil
	}
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func transcriptText(app *App) string {
	var b strings.Builder
	for _, item := range app.Threads.Snapshot() {
		b.WriteString(item.Text)
	}
	return b.String()
}

func TestShouldRenderUserTurnStartBroadcastOnEveryClient(t *testing.T) {
	mem, hub := startTestServer(t)
	left := NewTUI(Options{Dial: testDialer(mem)})
	right := NewTUI(Options{Dial: testDialer(mem)})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	left.subscribe(ctx)
	right.subscribe(ctx)
	waitFor(t, "left subscribe", func() bool { return left.currentClient() != nil })
	waitFor(t, "right subscribe", func() bool { return right.currentClient() != nil })

	ev := protocol.Envelope{Channel: protocol.ChannelAgent, Topic: protocol.TopicTurnStart}.Marshal(protocol.TurnEvent{Topic: protocol.TopicTurnStart, Text: "hi halo"})
	hub.Publish(ev)
	waitFor(t, "left user row", func() bool { return strings.Contains(transcriptText(left), "hi halo") })
	waitFor(t, "right user row", func() bool { return strings.Contains(transcriptText(right), "hi halo") })
}

func TestShouldReconnectAndResumeFromLastSequence(t *testing.T) {
	mem, hub := startTestServer(t)
	app := NewTUI(Options{Dial: testDialer(mem)})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	app.subscribe(ctx)

	ev := protocol.Envelope{Channel: protocol.ChannelAgent, Topic: protocol.TopicTextDelta}.Marshal(protocol.TurnEvent{Topic: protocol.TopicTextDelta, Text: "first"})
	hub.Publish(ev)
	waitFor(t, "first delta", func() bool { return strings.Contains(transcriptText(app), "first") })

	firstClient := app.currentClient()
	if firstClient == nil {
		t.Fatal("no client after subscribe")
	}
	_ = firstClient.Close()
	waitFor(t, "reconnect", func() bool {
		current := app.currentClient()
		return current != nil && current != firstClient
	})

	ev = protocol.Envelope{Channel: protocol.ChannelAgent, Topic: protocol.TopicTextDelta}.Marshal(protocol.TurnEvent{Topic: protocol.TopicTextDelta, Text: " second"})
	hub.Publish(ev)
	waitFor(t, "delta after reconnect", func() bool { return strings.Contains(transcriptText(app), "first second") })
}
