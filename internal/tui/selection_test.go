package tui

import (
	"context"
	"testing"

	"github.com/bluespada/ox/internal/protocol"
	tuistate "github.com/bluespada/ox/internal/tui/state"
)

func TestShouldShowSavedSelectionWhenAgentRefCarriesIt(t *testing.T) {
	previous := tuistate.UI.Get()
	t.Cleanup(func() { tuistate.UI.Set(previous) })
	tuistate.UI.Set(tuistate.UIState{Model: "openai/base", Effort: "low"})
	mem, hub, server := startTestServer(t)
	server.RegisterActions(&replayActions{
		hub:       hub,
		selection: protocol.ModelPayload{Model: "openai/gpt", Effort: "high"},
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

	if ui := tuistate.UI.Get(); ui.Model != "openai/gpt" || ui.Effort != "high" {
		t.Fatalf("displayed selection = %q/%q, want openai/gpt high", ui.Model, ui.Effort)
	}
}

func TestShouldKeepConfiguredSelectionWhenAgentRefHasNone(t *testing.T) {
	previous := tuistate.UI.Get()
	t.Cleanup(func() { tuistate.UI.Set(previous) })
	tuistate.UI.Set(tuistate.UIState{Model: "openai/base", Effort: "low"})
	mem, hub, server := startTestServer(t)
	server.RegisterActions(&replayActions{hub: hub})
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

	if ui := tuistate.UI.Get(); ui.Model != "openai/base" || ui.Effort != "low" {
		t.Fatalf("displayed selection = %q/%q, want the configured openai/base low", ui.Model, ui.Effort)
	}
}
