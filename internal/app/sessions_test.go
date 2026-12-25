package app

import (
	"context"
	"strings"
	"testing"

	"github.com/bluespada/ox/internal/config"
	"github.com/bluespada/ox/internal/core/sessions"
	"github.com/bluespada/ox/internal/schema/events/payload"
	"github.com/bluespada/ox/internal/schema/transport"
	"github.com/bluespada/ox/internal/tui/state"
)

func TestShouldReplayTranscriptWhenResumingSession(t *testing.T) {
	env := setupConfig(t, "{}", "")
	a := newStoreTestApp(env)
	first, err := a.ensureStore()
	if err != nil {
		t.Fatalf("ensureStore() error = %v", err)
	}
	if _, err := first.AppendMessage(&transport.Message{Role: transport.RoleUser, Text: "old question"}, sessions.MessageMeta{}); err != nil {
		t.Fatal(err)
	}
	a.newSession()

	store := state.New(state.State{})
	c := newTurnController(context.Background(), a, store)
	if err := c.ResumeSession(first.ID()); err != nil {
		t.Fatalf("ResumeSession() error = %v", err)
	}
	entries := store.Get().Entries
	if len(entries) != 1 || entries[0].Role != state.RoleUser || entries[0].Text != "old question" {
		t.Fatalf("entries = %+v, want the replayed user entry", entries)
	}
}

func TestShouldReplayCompactionRowWhenResumingCompactedSession(t *testing.T) {
	server, _ := newRecordingSSEServer(t, completionsSSE)
	env := setupConfig(t, `{"defaultModel":"test/m","defaultEffort":"high","compaction":{"keepRecentTokens":1}}`, providerModels(server.URL, "openai-completions"))
	env.env["OX_TEST_KEY"] = "secret"
	env.env["OX_TEST_HEADER"] = "header-value"
	snapshot, err := config.LoadLayers(env.paths)
	if err != nil {
		t.Fatalf("LoadLayers() error = %v", err)
	}
	a := newStoreTestApp(env)
	a.snapshot = snapshot
	a.httpClient = server.HTTPClient
	a.lookupEnv = env.lookupEnv
	store, err := a.ensureStore()
	if err != nil {
		t.Fatalf("ensureStore() error = %v", err)
	}
	for range 2 {
		message := transport.Message{Role: transport.RoleUser, Text: strings.Repeat("a", 4000)}
		if _, err := store.AppendMessage(&message, sessions.MessageMeta{}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := a.compactActiveSession(context.Background(), payload.ReasonManual); err != nil {
		t.Fatalf("compactActiveSession() error = %v", err)
	}
	a.newSession()

	screen := state.New(state.State{})
	c := newTurnController(context.Background(), a, screen)
	if err := c.ResumeSession(store.ID()); err != nil {
		t.Fatalf("ResumeSession() error = %v", err)
	}
	entries := screen.Get().Entries
	if len(entries) == 0 || entries[0].Role != state.RoleCompact {
		t.Fatalf("entries = %+v, want the compaction row replayed first, above the kept rows", entries)
	}
	first := entries[0]
	if first.Text != "hello" {
		t.Fatalf("compaction row = %+v, want the saved summary text", first)
	}
	if first.TokensBefore == 0 {
		t.Fatalf("compaction row = %+v, want the recorded token count", first)
	}
	for i, entry := range entries[1:] {
		if entry.Role == state.RoleCompact {
			t.Fatalf("entries[%d] = %+v, want the compact row only once at the top", i+1, entry)
		}
	}
}

func TestShouldShowNewSessionNoteWhenCommandRuns(t *testing.T) {
	env := setupConfig(t, "{}", "")
	a := newStoreTestApp(env)
	store := state.New(state.State{})
	c := newTurnController(context.Background(), a, store)
	if _, err := a.ensureStore(); err != nil {
		t.Fatal(err)
	}
	c.submit("/new")
	if a.activeStore() != nil {
		t.Fatal("activeStore() != nil after /new, want the session closed")
	}
	if entries := store.Get().Entries; len(entries) != 1 || entries[0].Text != "new session" {
		t.Fatalf("entries = %+v, want a new session note", entries)
	}
}
func TestShouldRestoreStatusFiguresWhenResumingSession(t *testing.T) {
	server, _ := newRecordingSSEServer(t, completionsSSE)
	env := setupProvider(t, server.URL, "openai-completions")
	a := newStoreTestApp(env)
	first, err := a.ensureStore()
	if err != nil {
		t.Fatalf("ensureStore() error = %v", err)
	}
	usage := &transport.Usage{Input: 4, Output: 2, CacheRead: 94, TotalTokens: 100, Cost: &transport.Cost{Total: 0.002}}
	if _, err := first.AppendMessage(&transport.Message{Role: transport.RoleAssistant, Text: "hi"}, sessions.MessageMeta{Usage: usage}); err != nil {
		t.Fatal(err)
	}
	if _, err := first.AppendMessage(&transport.Message{Role: transport.RoleAssistant, Text: "again"}, sessions.MessageMeta{Usage: usage}); err != nil {
		t.Fatal(err)
	}
	a.newSession()

	store := state.New(state.State{})
	c := newTurnController(context.Background(), a, store)
	if err := c.ResumeSession(first.ID()); err != nil {
		t.Fatalf("ResumeSession() error = %v", err)
	}
	status := store.Get().Status
	if status.Usage == nil || status.Usage.Cost == nil || status.Usage.Cost.Total < 0.004 {
		t.Fatalf("usage = %+v, want both responses summed", status.Usage)
	}
	if status.LastUsage == nil || status.LastUsage.CacheRead != 94 {
		t.Fatalf("last usage = %+v, want the cache numbers restored", status.LastUsage)
	}
	if status.ContextUsed != 100 {
		t.Fatalf("context used = %d, want 100", status.ContextUsed)
	}
}
