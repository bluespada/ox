package tui

import (
	"context"
	"testing"

	"github.com/bluespada/ox/internal/protocol"
	tuistate "github.com/bluespada/ox/internal/tui/state"
)

func TestShouldRestoreIndicatorWhenReplayReportsRunningTurn(t *testing.T) {
	previous := tuistate.Indicator.Get()
	t.Cleanup(func() { tuistate.Indicator.Set(previous) })
	tuistate.Indicator.Set(tuistate.IndicatorState{})
	mem, hub, server := startTestServer(t)
	server.RegisterActions(&replayActions{hub: hub, turn: &protocol.TurnStatus{
		Status:    protocol.StatusReasoning,
		Input:     1200,
		Output:    340,
		StartedMs: 1700000000000,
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

	got := tuistate.Indicator.Get()
	want := tuistate.IndicatorState{
		Active:    true,
		Status:    protocol.StatusReasoning,
		StartedMs: 1700000000000,
	}
	if got != want {
		t.Fatalf("indicator = %+v, want %+v", got, want)
	}
	if turn := tuistate.Usage.Get().Turn; turn.Input != 1200 || turn.Output != 340 {
		t.Fatalf("turn usage = %+v, want 1200/340 restored", turn)
	}
}

func TestShouldHideIndicatorWhenReplayReportsNoTurn(t *testing.T) {
	previous := tuistate.Indicator.Get()
	t.Cleanup(func() { tuistate.Indicator.Set(previous) })
	tuistate.Indicator.Set(tuistate.IndicatorState{Active: true, Status: protocol.StatusWorking, StartedMs: 123})
	mem, hub, server := startTestServer(t)
	server.RegisterActions(&replayActions{
		hub:        hub,
		transcript: []protocol.TranscriptItem{{Kind: protocol.TranscriptUser, Text: "old prompt"}},
	})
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

	if got := tuistate.Indicator.Get(); got != (tuistate.IndicatorState{}) {
		t.Fatalf("indicator = %+v, want the zero state", got)
	}
}
