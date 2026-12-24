package app

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/bluespada/ox/internal/config"
	"github.com/bluespada/ox/internal/core/bus"
	coreSessions "github.com/bluespada/ox/internal/core/sessions"
	"github.com/bluespada/ox/internal/schema/events"
	"github.com/bluespada/ox/internal/schema/events/payload"
	"github.com/bluespada/ox/internal/schema/transport"
)

func newCompactionApp(t *testing.T, response string) (*App, *requestLog, chan payload.CompactionPayload) {
	t.Helper()
	server, log := newRecordingSSEServer(t, response)
	env := setupConfig(t, `{"defaultModel":"test/m","defaultEffort":"high","compaction":{"keepRecentTokens":100}}`, providerModels(server.URL, "openai-completions"))
	env.env["OX_TEST_KEY"] = "secret"
	env.env["OX_TEST_HEADER"] = "header-value"
	snapshot, err := config.LoadLayers(env.paths)
	if err != nil {
		t.Fatalf("LoadLayers() error = %v", err)
	}
	eventBus, err := bus.New(bus.Options{})
	if err != nil {
		t.Fatalf("bus.New() error = %v", err)
	}
	t.Cleanup(func() { _ = eventBus.Shutdown(context.Background()) })
	seen := make(chan payload.CompactionPayload, 8)
	for _, name := range compactionTopics {
		if err := eventBus.On(name, func(_ context.Context, ev payload.CompactionPayload) {
			seen <- ev
		}); err != nil {
			t.Fatalf("On(%s) error = %v", name, err)
		}
	}
	a := &App{
		bus:          eventBus,
		opts:         Options{},
		cwd:          env.cwd,
		home:         env.home,
		sessionsRoot: env.sessionsRoot,
		httpClient:   server.HTTPClient,
		lookupEnv:    env.lookupEnv,
		snapshot:     snapshot,
	}
	return a, log, seen
}

func seedLongMessages(t *testing.T, a *App, count int) {
	t.Helper()
	store, err := a.ensureStore()
	if err != nil {
		t.Fatalf("ensureStore() error = %v", err)
	}
	for range count {
		message := transport.Message{Role: transport.RoleUser, Text: strings.Repeat("a", 4000)}
		if _, err := store.AppendMessage(&message, coreSessions.MessageMeta{}); err != nil {
			t.Fatalf("AppendMessage() error = %v", err)
		}
	}
}

func TestShouldSummarizeThroughFreshAgentWhenCompactionRuns(t *testing.T) {
	a, log, seen := newCompactionApp(t, completionsSSE)
	seedLongMessages(t, a, 2)
	result, err := a.compactActiveSession(context.Background(), payload.ReasonManual)
	if err != nil {
		t.Fatalf("compactActiveSession() error = %v", err)
	}
	if result.Summary != "hello" {
		t.Fatalf("Summary = %q, want the provider text", result.Summary)
	}
	requests := log.all()
	if len(requests) != 1 {
		t.Fatalf("requests = %d, want one summarization request", len(requests))
	}
	if !strings.Contains(string(requests[0].body), "summarize") {
		t.Fatalf("request body = %s, want the summarization prompt", requests[0].body)
	}
	// The bus runs one handler goroutine per event name, so these arrive in
	// any order; the reducer is order-tolerant for that reason.
	got := map[string]bool{}
	for range 3 {
		got[(<-seen).Type] = true
	}
	for _, name := range []string{events.EventSessionCompactStart, events.EventSessionCompactResult, events.EventSessionCompact} {
		if !got[name] {
			t.Fatalf("events = %v, want %s published", got, name)
		}
	}
}

func TestShouldRejectCompactionWhenSummaryHitsLengthLimit(t *testing.T) {
	a, _, seen := newCompactionApp(t, lengthStopSSE)
	seedLongMessages(t, a, 2)
	if _, err := a.compactActiveSession(context.Background(), payload.ReasonManual); !errors.Is(err, ErrCompactionTruncated) {
		t.Fatalf("compactActiveSession() error = %v, want ErrCompactionTruncated", err)
	}
	store := a.activeStore()
	if entries := store.Entries(); len(entries) != 2 {
		t.Fatalf("entries = %d, want the session untouched after a truncated summary", len(entries))
	}
	got := map[string]payload.CompactionPayload{}
	for range 3 {
		ev := <-seen
		got[ev.Type] = ev
	}
	if _, ok := got[events.EventSessionCompactStart]; !ok {
		t.Fatalf("events = %v, want the start event published", got)
	}
	if ev, ok := got[events.EventSessionCompactErr]; !ok || ev.Error == "" {
		t.Fatalf("error event = %+v, want one carrying the failure", ev)
	}
}

func TestShouldRejectSummarizerToolCallWhenSummaryArrives(t *testing.T) {
	summarizer := compactionSummarizer{
		model: transport.Model{ID: "m"},
		stream: func(_ context.Context, _ *transport.Request) (transport.Stream, error) {
			return newStaticStream(transport.Event{
				Type:    events.EventDone,
				Message: &transport.AssistantMessage{Text: "ok", ToolCalls: []transport.ToolCall{{ID: "1", Name: "shell"}}},
			}), nil
		},
	}
	if _, _, err := summarizer.Summarize(context.Background(), "sys", "prompt"); !errors.Is(err, ErrCompactionToolCall) {
		t.Fatalf("Summarize() error = %v, want ErrCompactionToolCall", err)
	}
}

func TestShouldRejectEmptySummarizerTextWhenSummaryArrives(t *testing.T) {
	summarizer := compactionSummarizer{
		model: transport.Model{ID: "m"},
		stream: func(_ context.Context, _ *transport.Request) (transport.Stream, error) {
			return newStaticStream(transport.Event{Type: events.EventDone, Message: &transport.AssistantMessage{Text: ""}}), nil
		},
	}
	if _, _, err := summarizer.Summarize(context.Background(), "sys", "prompt"); !errors.Is(err, ErrCompactionEmpty) {
		t.Fatalf("Summarize() error = %v, want ErrCompactionEmpty", err)
	}
}

func TestShouldStayIdleWhenModelWindowIsUnknown(t *testing.T) {
	server, _ := newScriptedServer(t, scriptedResponse{body: completionsSSE})
	env := setupConfig(t, `{"defaultModel":"test/m","compaction":{"triggerPercent":50}}`, providerModels(server.URL, "openai-completions"))
	env.env["OX_TEST_KEY"] = "secret"
	env.env["OX_TEST_HEADER"] = "header-value"
	snapshot, err := config.LoadLayers(env.paths)
	if err != nil {
		t.Fatalf("LoadLayers() error = %v", err)
	}
	// providerModels declares no maxContext, so the trigger stays disabled
	// until the window is known.
	a := &App{
		opts:         Options{},
		cwd:          env.cwd,
		home:         env.home,
		sessionsRoot: env.sessionsRoot,
		httpClient:   server.HTTPClient,
		lookupEnv:    env.lookupEnv,
		snapshot:     snapshot,
	}
	store, err := a.ensureStore()
	if err != nil {
		t.Fatalf("ensureStore() error = %v", err)
	}
	seedLongMessages(t, a, 2)
	if a.compactionDue(store) {
		t.Fatal("compactionDue() = true with no configured maxContext, want false")
	}
}

func TestShouldReportCompactionDueWhenContextCrossesWindowShare(t *testing.T) {
	server, _ := newScriptedServer(t, scriptedResponse{body: completionsSSE})
	models := strings.Replace(providerModels(server.URL, "openai-completions"), `"maxOutput": 128`, `"maxOutput": 128, "maxContext": 4000`, 1)
	env := setupConfig(t, `{"defaultModel":"test/m","compaction":{"triggerPercent":50}}`, models)
	env.env["OX_TEST_KEY"] = "secret"
	env.env["OX_TEST_HEADER"] = "header-value"
	snapshot, err := config.LoadLayers(env.paths)
	if err != nil {
		t.Fatalf("LoadLayers() error = %v", err)
	}
	a := &App{
		opts:         Options{},
		cwd:          env.cwd,
		home:         env.home,
		sessionsRoot: env.sessionsRoot,
		httpClient:   server.HTTPClient,
		lookupEnv:    env.lookupEnv,
		snapshot:     snapshot,
	}
	store, err := a.ensureStore()
	if err != nil {
		t.Fatalf("ensureStore() error = %v", err)
	}
	seedLongMessages(t, a, 3)
	if !a.compactionDue(store) {
		t.Fatal("compactionDue() = false after 3000 tokens crossed 50% of the 3872 usable window, want true")
	}
}

func TestShouldSkipCompactionDueAtThresholdAfterOneFailedAtSameSize(t *testing.T) {
	server, _ := newScriptedServer(t, scriptedResponse{body: completionsSSE})
	models := strings.Replace(providerModels(server.URL, "openai-completions"), `"maxOutput": 128`, `"maxOutput": 128, "maxContext": 4000`, 1)
	env := setupConfig(t, `{"defaultModel":"test/m","compaction":{"triggerPercent":50}}`, models)
	env.env["OX_TEST_KEY"] = "secret"
	env.env["OX_TEST_HEADER"] = "header-value"
	snapshot, err := config.LoadLayers(env.paths)
	if err != nil {
		t.Fatalf("LoadLayers() error = %v", err)
	}
	a := &App{
		opts:         Options{},
		cwd:          env.cwd,
		home:         env.home,
		sessionsRoot: env.sessionsRoot,
		httpClient:   server.HTTPClient,
		lookupEnv:    env.lookupEnv,
		snapshot:     snapshot,
	}
	store, err := a.ensureStore()
	if err != nil {
		t.Fatalf("ensureStore() error = %v", err)
	}
	seedLongMessages(t, a, 1)
	a.compactFailedAt.Store(int64(store.ContextTokens()))
	if a.compactionDue(store) {
		t.Fatal("compactionDue() = true after a failed compaction at the same context size, want false")
	}
}

func TestShouldReportNoActiveSessionWhenCompactingBeforeStoreExists(t *testing.T) {
	a := &App{}
	if _, err := a.compactActiveSession(context.Background(), payload.ReasonManual); !errors.Is(err, ErrNoActiveSession) {
		t.Fatalf("compactActiveSession() error = %v, want ErrNoActiveSession", err)
	}
}

type staticStream struct {
	items []transport.Event
	index int
}

func newStaticStream(items ...transport.Event) *staticStream { return &staticStream{items: items} }

func (s *staticStream) Next() (transport.Event, error) {
	if s.index >= len(s.items) {
		return transport.Event{}, io.EOF
	}
	ev := s.items[s.index]
	s.index++
	return ev, nil
}

func (s *staticStream) Close() error { return nil }

const lengthStopSSE = `data: {"id":"chatcmpl-1","model":"m","choices":[{"index":0,"delta":{"content":"partial"}}]}

data: {"id":"chatcmpl-1","model":"m","choices":[{"index":0,"delta":{},"finish_reason":"length"}]}

data: {"id":"chatcmpl-1","model":"m","choices":[],"usage":{"prompt_tokens":5,"completion_tokens":1,"total_tokens":6}}

data: [DONE]

`
