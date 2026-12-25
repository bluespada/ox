package app

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bluespada/ox/internal/config"
	"github.com/bluespada/ox/internal/core/agent"
	"github.com/bluespada/ox/internal/core/bus"
	"github.com/bluespada/ox/internal/core/sessions"
	"github.com/bluespada/ox/internal/schema/events"
	"github.com/bluespada/ox/internal/schema/events/payload"
	"github.com/bluespada/ox/internal/tui/state"
)

const testAgentID = "0193a7b2-0000-7000-8000-000000000001"

// sessionAgentID returns the recorded agent IDs of every session in env,
// keyed by session ID.
func sessionAgentIDs(t *testing.T, env *testEnv) map[string]string {
	t.Helper()
	matches := sessionFilePaths(t, env)
	out := make(map[string]string, len(matches))
	for _, match := range matches {
		base := filepath.Base(match)
		id := base[strings.LastIndexByte(base, '_')+1:]
		store, err := sessions.OpenStoreReadOnly(match, id)
		if err != nil {
			t.Fatalf("OpenStoreReadOnly error: %v", err)
		}
		out[id] = store.AgentID()
		_ = store.Close()
	}
	return out
}

func newAgentIDApp(t *testing.T, settings string) (*App, *bus.Bus) {
	t.Helper()
	server, _ := newScriptedServer(t, scriptedResponse{body: completionsSSE})
	env := setupConfig(t, settings, providerModels(server.URL, "openai-completions"))
	env.env["OX_TEST_KEY"] = "secret"
	env.env["OX_TEST_HEADER"] = "header-value"
	snapshot, err := config.LoadLayers(env.paths)
	if err != nil {
		t.Fatalf("LoadLayers error: %v", err)
	}
	eventBus, err := bus.New(bus.Options{})
	if err != nil {
		t.Fatalf("bus.New error: %v", err)
	}
	t.Cleanup(func() { _ = eventBus.Shutdown(context.Background()) })
	a := &App{
		bus:          eventBus,
		cwd:          env.cwd,
		home:         env.home,
		sessionsRoot: env.sessionsRoot,
		nowFunc:      func() time.Time { return env.now },
		httpClient:   server.HTTPClient,
		lookupEnv:    env.lookupEnv,
		snapshot:     snapshot,
		agentID:      agent.ID(testAgentID),
	}
	return a, eventBus
}

func TestShouldStampAgentOnTurnEventsWhenTurnRuns(t *testing.T) {
	a, eventBus := newAgentIDApp(t, `{"defaultModel":"test/m"}`)
	got := make(chan payload.TurnEvent, 32)
	for _, name := range turnTopics {
		if err := eventBus.On(name, func(_ context.Context, ev payload.TurnEvent) { got <- ev }); err != nil {
			t.Fatalf("bus.On(%s) error: %v", name, err)
		}
	}

	if err := a.runTurnTo(context.Background(), "hi", agent.DiscardOutput{}, agent.Hooks{}); err != nil {
		t.Fatalf("runTurnTo error: %v", err)
	}

	select {
	case ev := <-got:
		if ev.Agent != testAgentID {
			t.Fatalf("turn event Agent = %q, want %q", ev.Agent, testAgentID)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no turn event arrived")
	}
}

func TestShouldStampAgentOnCompactionEventsWhenCompactionRuns(t *testing.T) {
	a, eventBus := newAgentIDApp(t, `{"defaultModel":"test/m","compaction":{"keepRecentTokens":1}}`)
	seedLongMessages(t, a, 2)
	got := make(chan payload.CompactionPayload, 8)
	for _, name := range compactionTopics {
		if err := eventBus.On(name, func(_ context.Context, ev payload.CompactionPayload) { got <- ev }); err != nil {
			t.Fatalf("bus.On(%s) error: %v", name, err)
		}
	}

	if _, err := a.compactActiveSession(context.Background(), payload.ReasonManual); err != nil {
		t.Fatalf("compactActiveSession error: %v", err)
	}

	for range 3 {
		select {
		case ev := <-got:
			if ev.Agent != testAgentID {
				t.Fatalf("compaction event Agent = %q, want %q", ev.Agent, testAgentID)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("compaction event never arrived")
		}
	}
}

func TestShouldStampAgentOnQueueEventsWhenQueueEmits(t *testing.T) {
	a, eventBus := newAgentIDApp(t, `{"defaultModel":"test/m"}`)
	got := make(chan payload.QueuePayload, 8)
	if err := eventBus.On(events.EventQueueEnqueued, func(_ context.Context, ev payload.QueuePayload) { got <- ev }); err != nil {
		t.Fatalf("bus.On error: %v", err)
	}
	c := newTurnController(context.Background(), a, state.New(state.State{}))
	c.emit(events.EventQueueEnqueued, agent.QueueEvent{Text: "next", Mode: agent.ModeSteer})

	select {
	case ev := <-got:
		if ev.Agent != testAgentID {
			t.Fatalf("queue event Agent = %q, want %q", ev.Agent, testAgentID)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("queue event never arrived")
	}
}

func TestShouldRecordAgentIDInSessionMetaWhenTurnRuns(t *testing.T) {
	a, _ := newAgentIDApp(t, `{"defaultModel":"test/m"}`)
	if err := a.runTurnTo(context.Background(), "hi", agent.DiscardOutput{}, agent.Hooks{}); err != nil {
		t.Fatalf("runTurnTo error: %v", err)
	}
	store := a.activeStore()
	if store == nil {
		t.Fatal("activeStore() = nil, want a session")
	}
	defer func() { _ = store.Close() }()
	if got := store.AgentID(); got != testAgentID {
		t.Errorf("session AgentID() = %q, want %q", got, testAgentID)
	}
}

func TestShouldGiveEveryRunItsOwnAgentIDWhenRunTwice(t *testing.T) {
	server, _ := newScriptedServer(t, scriptedResponse{body: completionsSSE}, scriptedResponse{body: completionsSSE})
	env := setupProvider(t, server.URL, "openai-completions")
	var firstOut, firstErr bytes.Buffer
	if err := runTest(env, server, Options{Prompt: "hi"}, strings.NewReader(""), &firstOut, &firstErr, nil); err != nil {
		t.Fatalf("first run() error: %v", err)
	}
	var secondOut, secondErr bytes.Buffer
	if err := runTest(env, server, Options{Prompt: "hi"}, strings.NewReader(""), &secondOut, &secondErr, nil); err != nil {
		t.Fatalf("second run() error: %v", err)
	}
	recorded := sessionAgentIDs(t, env)
	if len(recorded) != 2 {
		t.Fatalf("sessions = %d, want one per run", len(recorded))
	}
	ids := map[string]bool{}
	for sessionID, agentID := range recorded {
		if len(agentID) != 36 {
			t.Errorf("session %s agent ID = %q, want a 36-char UUID", sessionID, agentID)
		}
		ids[agentID] = true
	}
	if len(ids) != 2 {
		t.Errorf("agent IDs = %v, want a fresh ID per run", ids)
	}
}
