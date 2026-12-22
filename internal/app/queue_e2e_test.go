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
	"github.com/bluespada/ox/internal/schema/events"
	"github.com/bluespada/ox/internal/schema/events/payload"
	"github.com/bluespada/ox/internal/tui"
	tuistate "github.com/bluespada/ox/internal/tui/state"
)

func TestE2EScreenQueuesSecondSubmitWhileBusy(t *testing.T) {
	release := make(chan struct{})
	requests := make(chan string, 4)
	server := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		requests <- string(data)
		if len(requests) == 1 {
			<-release
		}
		w.Header().Set("content-type", "text/event-stream")
		_, _ = io.WriteString(w, completionsSSE)
	}))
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
	var out, errOut bytes.Buffer
	a := &App{
		bus:        eventBus,
		opts:       Options{Prompt: "hi"},
		cwd:        env.cwd,
		home:       env.home,
		nowFunc:    func() time.Time { return env.now },
		term:       tui.NewLine(strings.NewReader(""), &out),
		out:        &out,
		errOut:     &errOut,
		httpClient: server.HTTPClient,
		lookupEnv:  env.lookupEnv,
		snapshot:   snapshot,
	}
	screen, err := tui.New(tui.Options{
		Listen: func(handler func(payload.TurnEvent)) error {
			for _, name := range turnTopics {
				if err := a.bus.On(name, func(_ context.Context, ev payload.TurnEvent) { handler(ev) }); err != nil {
					return err
				}
			}
			return nil
		},
	})
	if err != nil {
		t.Fatalf("tui.New error: %v", err)
	}
	controls := newTurnController(context.Background(), a, screen.Store)
	screen.OnSubmit = controls.submit
	screen.OnFlush = controls.flush
	screen.OnCancel = controls.cancel
	provider, err := screen.Screen()
	if err != nil {
		t.Fatalf("Screen error: %v", err)
	}
	h := rentest.Render(t, provider, rentest.Size{Width: 80, Height: 20})
	t.Cleanup(h.Close)

	h.Type("first")
	h.Key(ranch.KeyEnter)
	select {
	case <-requests:
	case <-time.After(2 * time.Second):
		t.Fatal("first request never arrived")
	}
	h.Type("second")
	h.Key(ranch.KeyEnter)
	if !h.WaitFor(func() bool { return len(screen.Store.Get().Queue) == 1 }) {
		t.Fatalf("queue = %+v, want the second message queued while busy", screen.Store.Get().Queue)
	}
	close(release)
	select {
	case second := <-requests:
		if !strings.Contains(second, "second") {
			t.Fatalf("second request = %s, want the queued message", second)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("queued message never reached a second provider request")
	}
	_ = tuistate.Queued{}
	_ = events.EventInputSubmit
}
