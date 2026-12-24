package app

import (
	"context"
	"testing"

	"github.com/bluespada/ox/internal/core/sessions"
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
