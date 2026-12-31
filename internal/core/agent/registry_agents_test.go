package agent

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
	rt := newTestManager()
	defer func() { _ = rt.Close(context.TODO()) }()
	pool := newTestRegistryPool(ctx, hub, rt, &RegistryDeps{})
	defer pool.Close()

	first, err := pool.NewAgent(ctx, "", "", cwd, false, false)
	if err != nil {
		t.Fatalf("NewAgent() error = %v", err)
	}
	second, err := pool.NewAgent(ctx, "", "", cwd, false, false)
	if err != nil {
		t.Fatalf("NewAgent() second error = %v", err)
	}
	if first.SessionID == "" || second.SessionID == "" || first.SessionID == second.SessionID {
		t.Fatalf("default NewAgent() session ids = %q, %q, want two distinct sessions", first.SessionID, second.SessionID)
	}
	root, err := sessions.DefaultRoot()
	if err != nil {
		t.Fatal(err)
	}
	if rows, err := sessions.List(root); err != nil || len(rows) != 0 {
		t.Fatalf("sessions on disk = %d (err %v), want none before a turn", len(rows), err)
	}

	if _, err := pool.NewAgent(ctx, "", "", cwd, true, false); err == nil {
		t.Fatal("NewAgent(resume without session) error = nil, want error")
	}

	store, err := sessions.CreateStore(root, cwd, sessions.StoreOptions{})
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	sessionID := store.ID()
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	scoped, err := pool.NewAgent(ctx, "", sessionID, cwd, false, false)
	if err != nil {
		t.Fatalf("NewAgent(session) error = %v", err)
	}
	if scoped.SessionID != sessionID {
		t.Fatalf("new agent session = %q, want %q", scoped.SessionID, sessionID)
	}
	scopedResume, err := pool.NewAgent(ctx, "", sessionID, cwd, true, false)
	if err != nil {
		t.Fatalf("NewAgent(resume session) error = %v", err)
	}
	if scopedResume.SessionID != sessionID {
		t.Fatalf("resume by session = %+v, want session %q", scopedResume, sessionID)
	}

	if _, err := pool.SubmitInput(ctx, second.SessionID, "hello"); err != nil {
		t.Fatalf("SubmitInput() error = %v", err)
	}
}

func TestShouldResolveExplicitResumeID(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	ctx := context.Background()
	cwd := t.TempDir()
	root, err := sessions.DefaultRoot()
	if err != nil {
		t.Fatal(err)
	}
	old, err := sessions.CreateStore(root, cwd, sessions.StoreOptions{})
	if err != nil {
		t.Fatal(err)
	}
	msg := protocol.Message{Role: protocol.RoleUser, Text: "first"}
	if _, err := old.AppendMessage(&msg, &sessions.MessageMeta{}); err != nil {
		t.Fatal(err)
	}
	oldID := old.ID()
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	newest, err := sessions.CreateStore(root, cwd, sessions.StoreOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := newest.AppendMessage(&msg, &sessions.MessageMeta{}); err != nil {
		t.Fatal(err)
	}
	if err := newest.Close(); err != nil {
		t.Fatal(err)
	}

	hub := transport.New()
	defer hub.Close()
	rt := newTestManager()
	defer func() { _ = rt.Close(context.TODO()) }()
	pool := newTestRegistryPool(ctx, hub, rt, &RegistryDeps{})
	defer pool.Close()

	ref, err := pool.NewAgent(ctx, "", oldID[:20], cwd, true, false)
	if err != nil {
		t.Fatalf("NewAgent(resume prefix) error = %v", err)
	}
	if ref.SessionID != oldID {
		t.Fatalf("resumed session = %q, want %q", ref.SessionID, oldID)
	}
	if _, err := pool.NewAgent(ctx, "", "no-such-session", cwd, true, false); err == nil {
		t.Fatal("NewAgent(resume unknown) error = nil, want error")
	}
}

func TestShouldSeedTheSessionStoreWithTheMintedID(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	ctx := context.Background()
	cwd := t.TempDir()
	hub := transport.New()
	defer hub.Close()
	rt := newTestManager()
	defer func() { _ = rt.Close(context.TODO()) }()
	pool := newTestRegistryPool(ctx, hub, rt, &RegistryDeps{})
	defer pool.Close()

	ref, err := pool.NewAgent(ctx, "", "", cwd, false, false)
	if err != nil {
		t.Fatalf("NewAgent() error = %v", err)
	}
	svc := pool.agents[ref.SessionID]
	if svc == nil {
		t.Fatalf("pool has no agent under session %q", ref.SessionID)
	}
	store, err := svc.sessions.Ensure()
	if err != nil {
		t.Fatalf("Ensure() error = %v", err)
	}
	defer func() { _ = store.Close() }()
	if store.ID() != ref.SessionID {
		t.Fatalf("session store ID = %q, want %q", store.ID(), ref.SessionID)
	}
	reopened, err := sessions.OpenStore(mustRoot(t), ref.SessionID, sessions.StoreOptions{ReadOnly: true})
	if err != nil {
		t.Fatalf("OpenStore(%q) error = %v", ref.SessionID, err)
	}
	defer func() { _ = reopened.Close() }()
	if reopened.ID() != ref.SessionID {
		t.Fatalf("reopened session ID = %q, want %q", reopened.ID(), ref.SessionID)
	}
}

func mustRoot(t *testing.T) string {
	t.Helper()
	root, err := sessions.DefaultRoot()
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func TestShouldRequireExistingSessionWhenResuming(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	cwd := t.TempDir()
	ctx := context.Background()
	hub := transport.New()
	defer hub.Close()
	rt := newTestManager()
	defer func() { _ = rt.Close(context.TODO()) }()
	pool := newTestRegistryPool(ctx, hub, rt, &RegistryDeps{})
	defer pool.Close()

	if _, err := pool.NewAgent(ctx, "", "no-such-session", cwd, true, false); err == nil {
		t.Fatal("NewAgent(resume unknown) error = nil, want error")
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
		if _, err := full.AppendMessage(&msg, &sessions.MessageMeta{}); err != nil {
			t.Fatalf("AppendMessage() error = %v", err)
		}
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
	rt := newTestManager()
	defer func() { _ = rt.Close(context.TODO()) }()
	pool := newTestRegistryPool(ctx, hub, rt, &RegistryDeps{})
	defer pool.Close()
	ref, err := pool.NewAgent(ctx, "", fullID, cwd, true, false)
	if err != nil {
		t.Fatalf("NewAgent(resume) error = %v", err)
	}
	if ref.SessionID != fullID {
		t.Fatalf("resumed session = %q, want %q", ref.SessionID, fullID)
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
		if _, err := store.AppendMessage(&msg, &sessions.MessageMeta{}); err != nil {
			t.Fatalf("AppendMessage() error = %v", err)
		}
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	hub := transport.New()
	defer hub.Close()
	rt := newTestManager()
	defer func() { _ = rt.Close(context.TODO()) }()
	pool := newTestRegistryPool(ctx, hub, rt, &RegistryDeps{})
	defer pool.Close()
	ref, err := pool.NewAgent(ctx, "", sessionID, cwd, false, false)
	if err != nil {
		t.Fatalf("NewAgent() error = %v", err)
	}
	view, err := pool.Transcript(ctx, ref.SessionID)
	if err != nil {
		t.Fatalf("Transcript() error = %v", err)
	}
	want := protocol.TranscriptView{
		Items: []protocol.TranscriptItem{
			{Kind: protocol.TranscriptUser, Text: "hello"},
			{Kind: protocol.TranscriptAssistant, Text: "world"},
		},
		Usage: protocol.UsageState{Turns: 1, CWD: cwd},
	}
	if !reflect.DeepEqual(view, want) {
		t.Fatalf("Transcript() = %+v, want %+v", view, want)
	}
}
