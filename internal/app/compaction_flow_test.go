package app

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/bluespada/ranch"
	"github.com/bluespada/ranch/pkg/rentest"

	"github.com/bluespada/ox/internal/config"
	"github.com/bluespada/ox/internal/core/bus"
	coreSessions "github.com/bluespada/ox/internal/core/sessions"
	"github.com/bluespada/ox/internal/schema/events/payload"
	"github.com/bluespada/ox/internal/schema/transport"
	"github.com/bluespada/ox/internal/tui"
	tuistate "github.com/bluespada/ox/internal/tui/state"
)

// newCompactionScreen builds a running screen wired to a scripted provider.
func newCompactionScreen(t *testing.T, settings string, models func(url string) string) (*App, *tui.App, *rentest.Handle) {
	t.Helper()
	server := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.ReadAll(r.Body)
		w.Header().Set("content-type", "text/event-stream")
		_, _ = io.WriteString(w, completionsSSE)
	}))
	env := setupConfig(t, settings, models(server.URL))
	env.env["OX_TEST_KEY"] = "secret"
	env.env["OX_TEST_HEADER"] = "header-value"
	snapshot, err := config.LoadLayers(env.paths)
	if err != nil {
		t.Fatal(err)
	}
	eventBus, err := bus.New(bus.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = eventBus.Shutdown(context.Background()) })
	var out, errOut bytes.Buffer
	a := &App{
		bus: eventBus, opts: Options{Prompt: "hi"}, cwd: env.cwd, home: env.home,
		nowFunc: func() time.Time { return env.now }, term: tui.NewLine(strings.NewReader(""), &out),
		out: &out, errOut: &errOut, httpClient: server.HTTPClient, lookupEnv: env.lookupEnv,
		snapshot: snapshot, sessionsRoot: env.sessionsRoot,
	}
	screen, err := tui.New(tui.Options{
		Commands: a.commandRegistry(),
		Listen: func(h func(payload.TurnEvent)) error {
			for _, name := range turnTopics {
				if err := eventBus.On(name, func(_ context.Context, ev payload.TurnEvent) { h(ev) }); err != nil {
					return err
				}
			}
			return nil
		},
		ListenCompaction: func(h func(payload.CompactionPayload)) error {
			for _, name := range compactionTopics {
				if err := eventBus.On(name, func(_ context.Context, ev payload.CompactionPayload) { h(ev) }); err != nil {
					return err
				}
			}
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	controls := newTurnController(context.Background(), a, screen.Store)
	screen.OnSubmit = controls.submit
	screen.OnFlush = controls.flush
	screen.OnCancel = controls.cancel
	provider, err := screen.Screen()
	if err != nil {
		t.Fatal(err)
	}
	h := rentest.Render(t, provider, rentest.Size{Width: 80, Height: 24})
	t.Cleanup(h.Close)
	return a, screen, h
}

func TestShouldRenderCompactRowAfterTypedCompactCommand(t *testing.T) {
	a, screen, h := newCompactionScreen(t, `{"defaultModel":"test/m","compaction":{"keepRecentTokens":1}}`, func(url string) string {
		return providerModels(url, "openai-completions")
	})
	store, err := a.ensureStore()
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		m := transport.Message{Role: transport.RoleUser, Text: strings.Repeat("a", 4000)}
		if _, err := store.AppendMessage(&m, coreSessions.MessageMeta{}); err != nil {
			t.Fatal(err)
		}
	}
	h.Type("/compact")
	h.Key(ranch.KeyEnter)
	if !h.WaitFor(func() bool {
		for _, e := range screen.Store.Get().Entries {
			if e.Role == tuistate.RoleCompact {
				return true
			}
		}
		return false
	}) {
		t.Fatalf("compact row never landed: %+v", screen.Store.Get().Entries)
	}
	entries := screen.Store.Get().Entries
	last := entries[len(entries)-1]
	if last.Role != tuistate.RoleCompact || last.TokensBefore == 0 {
		t.Fatalf("last row = %+v, want the compact row at the leaf with token counts", last)
	}
	if !strings.Contains(h.Text(), "[compacted]") {
		t.Fatalf("screen = %q, want the compact header visible", h.Text())
	}
}

func TestShouldRenderCompactRowOnScreenCreatedAfterEarlierCompaction(t *testing.T) {
	a, screen, _ := newCompactionScreen(t, `{"defaultModel":"test/m","compaction":{"keepRecentTokens":1}}`, func(url string) string {
		return providerModels(url, "openai-completions")
	})
	store, err := a.ensureStore()
	if err != nil {
		t.Fatal(err)
	}
	for range 4 {
		m := transport.Message{Role: transport.RoleUser, Text: strings.Repeat("a", 4000)}
		if _, err := store.AppendMessage(&m, coreSessions.MessageMeta{}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := a.compactActiveSession(context.Background(), payload.ReasonManual); err != nil {
		t.Fatal(err)
	}
	for range 4 {
		m := transport.Message{Role: transport.RoleUser, Text: strings.Repeat("b", 4000)}
		if _, err := store.AppendMessage(&m, coreSessions.MessageMeta{}); err != nil {
			t.Fatal(err)
		}
	}
	fresh, err := tui.New(tui.Options{
		Commands: a.commandRegistry(),
		Listen:   func(func(payload.TurnEvent)) error { return nil },
		ListenCompaction: func(h func(payload.CompactionPayload)) error {
			for _, name := range compactionTopics {
				if err := a.bus.On(name, func(_ context.Context, ev payload.CompactionPayload) { h(ev) }); err != nil {
					return err
				}
			}
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	_ = screen
	a.compactSession(context.Background(), payload.ReasonManual)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		for _, e := range fresh.Store.Get().Entries {
			if e.Role == tuistate.RoleCompact {
				return
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("compact row never landed on a fresh screen: %+v", fresh.Store.Get().Entries)
}
