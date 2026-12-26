package app

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/bluespada/ox/internal/core/sessions"
	"github.com/bluespada/ox/internal/protocol"
	"github.com/bluespada/ox/internal/transport"
)

func TestShouldCreateNewAgentByDefaultAndReuseOnResume(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	ctx := context.Background()
	cwd := t.TempDir()
	hub := transport.New()
	defer hub.Close()
	rt := newRuntimeService(cwd)
	defer rt.shutdown()
	pool := newAgentPool(ctx, hub, rt, Options{})
	defer pool.Close()

	first, err := pool.NewAgent(ctx, "", "", false, false)
	if err != nil {
		t.Fatalf("NewAgent() error = %v", err)
	}
	second, err := pool.NewAgent(ctx, "", "", false, false)
	if err != nil {
		t.Fatalf("NewAgent() second error = %v", err)
	}
	if first.ID == "" || second.ID == "" || first.ID == second.ID {
		t.Fatalf("default NewAgent() ids = %q, %q, want two distinct agents", first.ID, second.ID)
	}
	root, err := sessions.DefaultRoot()
	if err != nil {
		t.Fatal(err)
	}
	if first.SessionID != "" || second.SessionID != "" {
		t.Fatalf("default session ids = %q, %q, want none before a turn", first.SessionID, second.SessionID)
	}
	if rows, err := sessions.List(root); err != nil || len(rows) != 0 {
		t.Fatalf("sessions on disk = %d (err %v), want none before a turn", len(rows), err)
	}

	resumed, err := pool.NewAgent(ctx, "", "", true, false)
	if err != nil {
		t.Fatalf("NewAgent(resume) error = %v", err)
	}
	if resumed.ID != second.ID {
		t.Fatalf("resume without session = %q, want live agent %q", resumed.ID, second.ID)
	}

	store, err := sessions.CreateStore(root, cwd, sessions.StoreOptions{})
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	sessionID := store.ID()
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	scoped, err := pool.NewAgent(ctx, "", sessionID, false, false)
	if err != nil {
		t.Fatalf("NewAgent(session) error = %v", err)
	}
	if scoped.SessionID != sessionID {
		t.Fatalf("new agent session = %q, want %q", scoped.SessionID, sessionID)
	}
	scopedResume, err := pool.NewAgent(ctx, "", sessionID, true, false)
	if err != nil {
		t.Fatalf("NewAgent(resume session) error = %v", err)
	}
	if scopedResume.ID != scoped.ID || scopedResume.SessionID != sessionID {
		t.Fatalf("resume by session = %+v, want agent %q", scopedResume, scoped.ID)
	}

	if _, err := pool.SubmitInput(ctx, second.ID, "", "hello"); err != nil {
		t.Fatalf("SubmitInput() error = %v", err)
	}
}

func TestShouldSkipEmptySessionWhenResumingLatest(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	cwd := t.TempDir()
	root, err := sessions.DefaultRoot()
	if err != nil {
		t.Fatal(err)
	}
	base := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	full, err := sessions.CreateStore(root, cwd, sessions.StoreOptions{Clock: func() time.Time { return base }})
	if err != nil {
		t.Fatalf("CreateStore(full) error = %v", err)
	}
	fullID := full.ID()
	for _, msg := range []protocol.Message{
		{Role: protocol.RoleUser, Text: "hello"},
		{Role: protocol.RoleAssistant, Text: "world"},
	} {
		if _, err := full.StageMessage(&msg, sessions.MessageMeta{}); err != nil {
			t.Fatalf("StageMessage() error = %v", err)
		}
	}
	if err := full.CommitTurn(); err != nil {
		t.Fatalf("CommitTurn() error = %v", err)
	}
	if err := full.Close(); err != nil {
		t.Fatal(err)
	}
	empty, err := sessions.CreateStore(root, cwd, sessions.StoreOptions{Clock: func() time.Time { return base.Add(time.Minute) }})
	if err != nil {
		t.Fatalf("CreateStore(empty) error = %v", err)
	}
	if err := empty.Close(); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	hub := transport.New()
	defer hub.Close()
	rt := newRuntimeService(cwd)
	defer rt.shutdown()
	pool := newAgentPool(ctx, hub, rt, Options{})
	defer pool.Close()
	ref, err := pool.NewAgent(ctx, "", "", true, false)
	if err != nil {
		t.Fatalf("NewAgent(resume) error = %v", err)
	}
	if ref.SessionID != fullID {
		t.Fatalf("resumed session = %q, want newest session with turns %q", ref.SessionID, fullID)
	}
}

func TestShouldReplayDurableTranscriptForAgentBoundToSession(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	cwd := t.TempDir()
	root, err := sessions.DefaultRoot()
	if err != nil {
		t.Fatal(err)
	}
	store, err := sessions.CreateStore(root, cwd, sessions.StoreOptions{})
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	sessionID := store.ID()
	for _, msg := range []protocol.Message{
		{Role: protocol.RoleUser, Text: "hello"},
		{Role: protocol.RoleAssistant, Text: "world"},
	} {
		if _, err := store.StageMessage(&msg, sessions.MessageMeta{}); err != nil {
			t.Fatalf("StageMessage() error = %v", err)
		}
	}
	if err := store.CommitTurn(); err != nil {
		t.Fatalf("CommitTurn() error = %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	hub := transport.New()
	defer hub.Close()
	rt := newRuntimeService(cwd)
	defer rt.shutdown()
	pool := newAgentPool(ctx, hub, rt, Options{})
	defer pool.Close()
	ref, err := pool.NewAgent(ctx, "", sessionID, false, false)
	if err != nil {
		t.Fatalf("NewAgent() error = %v", err)
	}
	items, err := pool.Transcript(ctx, ref.ID)
	if err != nil {
		t.Fatalf("Transcript() error = %v", err)
	}
	want := []protocol.TranscriptItem{
		{Kind: protocol.TranscriptUser, Text: "hello"},
		{Kind: protocol.TranscriptAssistant, Text: "world"},
	}
	if !reflect.DeepEqual(items, want) {
		t.Fatalf("Transcript() = %+v, want %+v", items, want)
	}
}
