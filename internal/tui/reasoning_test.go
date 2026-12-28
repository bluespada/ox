package tui

import (
	"context"
	"testing"

	"github.com/bluespada/ox/internal/protocol"
	"github.com/bluespada/ox/internal/tui/components/threads"
)

func TestShouldRenderReasoningDeltasIntoOneReasoningRow(t *testing.T) {
	mem, hub, server := startTestServer(t)
	fake := newPoolFake()
	fake.useHub(hub)
	server.RegisterActions(fake)
	app := NewTUI(&Options{Dial: testDialer(mem)})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	app.subscribe(ctx)
	waitFor(t, "attach", func() bool { return app.sessionID() != "" })

	ev := protocol.Envelope{Channel: protocol.ChannelAgent, SessionID: app.sessionID(), Topic: protocol.TopicReasoningDelta}
	first := ev.Marshal(protocol.TurnEvent{Topic: protocol.TopicReasoningDelta, Text: "think"})
	second := ev.Marshal(protocol.TurnEvent{Topic: protocol.TopicReasoningDelta, Text: "ing"})
	hub.Publish(&first)
	hub.Publish(&second)
	waitFor(t, "reasoning row", func() bool {
		items := app.Threads.Snapshot()
		return len(items) == 1 && items[0].Kind == threads.KindReasoning && items[0].Text == "thinking"
	})
}
