package tui

import (
	"context"
	"reflect"
	"testing"

	"github.com/bluespada/ox/internal/protocol"
	"github.com/bluespada/ox/internal/tui/components/threads"
)

func TestShouldReplayThinkingDurationWhenTranscriptCarriesIt(t *testing.T) {
	mem, hub, server := startTestServer(t)
	server.RegisterActions(&replayActions{hub: hub, transcript: []protocol.TranscriptItem{
		{Kind: protocol.TranscriptReasoning, Text: "old thought", ThinkingMs: 12000},
		{Kind: protocol.TranscriptAssistant, Text: "old answer", TurnMs: 4000},
	}})
	app := NewTUI(&Options{Dial: testDialer(mem)})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	client, err := app.dial(ctx)
	if err != nil {
		t.Fatal(err)
	}
	app.setClient(client)
	if err := app.acquireAgent(ctx); err != nil {
		t.Fatalf("acquireAgent() error = %v", err)
	}
	if err := app.replay(ctx); err != nil {
		t.Fatalf("replay() error = %v", err)
	}

	want := []threads.Item{
		{Kind: threads.KindReasoning, Text: "old thought", DurationMs: 12000},
		{Kind: threads.KindAssistant, Text: "old answer"},
	}

	if got := app.Threads.Snapshot(); !reflect.DeepEqual(got, want) {
		t.Fatalf("transcript = %+v, want %+v", got, want)
	}
}
