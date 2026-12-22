package app

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/bluespada/ox/internal/config"
	"github.com/bluespada/ox/internal/core/bus"
	"github.com/bluespada/ox/internal/schema/events"
	"github.com/bluespada/ox/internal/schema/events/payload"
	"github.com/bluespada/ox/internal/tui"
)

func TestShouldEmitToolCallStartAndEndEventsOnBusWhenToolRuns(t *testing.T) {
	server, _ := newScriptedServer(t,
		scriptedResponse{body: completionsToolCallSSE},
		scriptedResponse{body: completionsSSE},
	)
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
	starts := make(chan payload.TurnEvent, 1)
	ends := make(chan payload.TurnEvent, 1)
	if err := eventBus.On(events.EventToolCallStart, func(_ context.Context, ev payload.TurnEvent) { starts <- ev }); err != nil {
		t.Fatalf("bus.On start error: %v", err)
	}
	if err := eventBus.On(events.EventToolCallEnd, func(_ context.Context, ev payload.TurnEvent) { ends <- ev }); err != nil {
		t.Fatalf("bus.On end error: %v", err)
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
	if err := a.runTurn(context.Background(), "hi"); err != nil {
		t.Fatalf("runTurn error: %v", err)
	}
	start := <-starts
	if start.Name != "codemode" || start.Seq == 0 {
		t.Errorf("tool_call_start = %#v, want sequenced codemode event", start)
	}
	end := <-ends
	if end.Name != "codemode" || end.Result != "2" || end.Error != "" || end.Seq <= start.Seq {
		t.Errorf("tool_call_end = %#v, want sequenced codemode result 2 after start", end)
	}
}
