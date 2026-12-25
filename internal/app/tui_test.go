package app

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/bluespada/ox/internal/config"
	"github.com/bluespada/ox/internal/core/agent"
	"github.com/bluespada/ox/internal/core/bus"
	"github.com/bluespada/ox/internal/schema/events"
	"github.com/bluespada/ox/internal/schema/events/payload"
	"github.com/bluespada/ox/internal/tui"
)

func TestShouldPublishSequencedTurnEventsOnOwnedTopics(t *testing.T) {
	server, _ := newScriptedServer(t, scriptedResponse{body: completionsSSE})
	env := setupProvider(t, server.URL, "openai-completions")
	snapshot, err := config.LoadLayers(env.paths)
	if err != nil {
		t.Fatalf("LoadLayers error: %v", err)
	}
	eventBus, err := bus.New(bus.Options{})
	if err != nil {
		t.Fatalf("bus.New error: %v", err)
	}
	t.Cleanup(func() { _ = eventBus.Shutdown(context.Background()) })
	got := make(chan payload.TurnEvent, 16)
	for _, name := range turnTopics {
		if err := eventBus.On(name, func(_ context.Context, ev payload.TurnEvent) { got <- ev }); err != nil {
			t.Fatalf("bus.On(%s) error: %v", name, err)
		}
	}
	var out, errOut bytes.Buffer
	a := &App{
		opts:       Options{Prompt: "hi"},
		cwd:        env.cwd,
		home:       env.home,
		nowFunc:    func() time.Time { return env.now },
		term:       tui.NewLine(strings.NewReader(""), &out),
		out:        &out,
		errOut:     &errOut,
		bus:        eventBus,
		httpClient: server.HTTPClient,
		lookupEnv:  env.lookupEnv,
		snapshot:   snapshot,
	}
	if err := a.runTurnTo(context.Background(), "hi", agent.DiscardOutput{}, agent.Hooks{}); err != nil {
		t.Fatalf("runTurnTo error: %v", err)
	}
	seen := map[uint64]payload.TurnEvent{}
	deadline := time.After(2 * time.Second)
	var last uint64
	for last == 0 {
		select {
		case ev := <-got:
			seen[ev.Seq] = ev
			if ev.Type == events.EventTurnEnd {
				last = ev.Seq
			}
		case <-deadline:
			t.Fatalf("timed out with %d events", len(seen))
		}
	}
	// Per-name handlers run on separate goroutines, so keep reading until the
	// whole sequence has landed.
	for len(seen) < int(last) {
		select {
		case ev := <-got:
			seen[ev.Seq] = ev
		case <-deadline:
			t.Fatalf("timed out with %d of %d events", len(seen), last)
		}
	}
	var text string
	for seq := uint64(1); seq <= uint64(len(seen)); seq++ {
		ev, ok := seen[seq]
		if !ok {
			t.Fatalf("missing seq %d", seq)
		}
		if ev.Type == events.EventTextDelta {
			text += ev.Text
		}
	}
	if text != "hello" {
		t.Fatalf("text = %q, want hello", text)
	}
	if seen[last].Type != events.EventTurnEnd || seen[last].Error != "" {
		t.Fatalf("last event = %+v, want turn end without error", seen[last])
	}
}
