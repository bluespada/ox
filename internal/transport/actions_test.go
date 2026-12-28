package transport

import (
	"context"
	"io"
	"log"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/bluespada/ox/internal/logger"
	"github.com/bluespada/ox/internal/network"
	"github.com/bluespada/ox/internal/protocol"
)

type fakeActions struct {
	agentID      string
	sessionID    string
	text         string
	err          error
	items        []protocol.TranscriptItem
	skills       []protocol.Skill
	mentions     []protocol.MentionFile
	mentionQuery string
	mentionDelay time.Duration
	reloadAgents int
}

func (f *fakeActions) SubmitInput(_ context.Context, agentID, sessionID, text string) (uint64, error) {
	f.agentID, f.sessionID, f.text = agentID, sessionID, text
	return 42, f.err
}

func (f *fakeActions) NewAgent(_ context.Context, parentID, sessionID string, resume, noSession bool) (protocol.AgentRef, error) {
	if f.err != nil {
		return protocol.AgentRef{}, f.err
	}
	return protocol.AgentRef{ID: "agent-new", SessionID: sessionID, Seq: 7}, nil
}

func (f *fakeActions) Transcript(_ context.Context, agentID string) ([]protocol.TranscriptItem, error) {
	f.agentID = agentID
	if f.err != nil {
		return nil, f.err
	}
	return f.items, nil
}

func (f *fakeActions) Skills(_ context.Context, agentID string) ([]protocol.Skill, error) {
	f.agentID = agentID
	if f.err != nil {
		return nil, f.err
	}
	return f.skills, nil
}

func (f *fakeActions) Mentions(_ context.Context, agentID, query string, _ int) ([]protocol.MentionFile, error) {
	f.agentID = agentID
	f.mentionQuery = query
	if f.mentionDelay > 0 {
		time.Sleep(f.mentionDelay)
	}
	if f.err != nil {
		return nil, f.err
	}
	return f.mentions, nil
}

func (f *fakeActions) Reload(_ context.Context) (int, error) {
	if f.err != nil {
		return 0, f.err
	}
	return f.reloadAgents, nil
}

func TestShouldSubmitInputThroughActionsRPC(t *testing.T) {
	hub := New()
	defer hub.Close()
	mem := network.NewMemory()
	defer mem.Close()
	listener, err := mem.Listen("ox")
	if err != nil {
		t.Fatal(err)
	}
	server, err := NewServer(listener, hub)
	if err != nil {
		t.Fatal(err)
	}
	actions := &fakeActions{}
	server.RegisterActions(actions)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = server.Serve(ctx) }()
	t.Cleanup(func() { _ = server.Shutdown(nil) }) //nolint:staticcheck // nil waits on the server's bounded shutdown timeout

	conn, err := mem.Dial(ctx, "ox")
	if err != nil {
		t.Fatal(err)
	}
	client := NewClient(conn)
	defer client.Close()
	callCtx, callCancel := context.WithTimeout(ctx, 2*time.Second)
	defer callCancel()
	seq, err := client.SubmitInput(callCtx, "agent-1", "session-1", "hello")
	if err != nil {
		t.Fatalf("SubmitInput() error = %v", err)
	}
	if seq != 42 {
		t.Fatalf("SubmitInput() seq = %d, want 42", seq)
	}
	if actions.agentID != "agent-1" || actions.sessionID != "session-1" || actions.text != "hello" {
		t.Fatalf("actions got = %+v", actions)
	}
}

func TestShouldCreateAgentThroughActionsRPC(t *testing.T) {
	hub := New()
	defer hub.Close()
	mem := network.NewMemory()
	defer mem.Close()
	listener, err := mem.Listen("ox")
	if err != nil {
		t.Fatal(err)
	}
	server, err := NewServer(listener, hub)
	if err != nil {
		t.Fatal(err)
	}
	server.RegisterActions(&fakeActions{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = server.Serve(ctx) }()
	t.Cleanup(func() { _ = server.Shutdown(nil) }) //nolint:staticcheck // nil waits on the server's bounded shutdown timeout
	conn, err := mem.Dial(ctx, "ox")
	if err != nil {
		t.Fatal(err)
	}
	client := NewClient(conn)
	defer client.Close()
	callCtx, callCancel := context.WithTimeout(ctx, 2*time.Second)
	defer callCancel()
	ref, err := client.NewAgent(callCtx, "", "session-1", true, false)
	if err != nil {
		t.Fatalf("NewAgent() error = %v", err)
	}
	if ref.ID != "agent-new" || ref.SessionID != "session-1" || ref.Seq != 7 {
		t.Fatalf("ref = %+v, want agent-new/session-1 seq 7", ref)
	}
}

func TestShouldReturnTranscriptThroughActionsRPC(t *testing.T) {
	hub := New()
	defer hub.Close()
	mem := network.NewMemory()
	defer mem.Close()
	listener, err := mem.Listen("ox")
	if err != nil {
		t.Fatal(err)
	}
	server, err := NewServer(listener, hub)
	if err != nil {
		t.Fatal(err)
	}
	actions := &fakeActions{items: []protocol.TranscriptItem{
		{Kind: protocol.TranscriptUser, Text: "hi"},
		{Kind: protocol.TranscriptTool, Name: "read", Text: "ok"},
	}}
	server.RegisterActions(actions)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = server.Serve(ctx) }()
	t.Cleanup(func() { _ = server.Shutdown(nil) }) //nolint:staticcheck // nil waits on the server's bounded shutdown timeout
	conn, err := mem.Dial(ctx, "ox")
	if err != nil {
		t.Fatal(err)
	}
	client := NewClient(conn)
	defer client.Close()
	callCtx, callCancel := context.WithTimeout(ctx, 2*time.Second)
	defer callCancel()
	items, err := client.Transcript(callCtx, "agent-1")
	if err != nil {
		t.Fatalf("Transcript() error = %v", err)
	}
	if actions.agentID != "agent-1" {
		t.Fatalf("transcript agent = %q, want agent-1", actions.agentID)
	}
	if len(items) != 2 || items[0].Kind != protocol.TranscriptUser || items[1].Name != "read" {
		t.Fatalf("transcript items = %+v, want user row and read tool row", items)
	}
}

func TestShouldReloadThroughActionsRPC(t *testing.T) {
	hub := New()
	defer hub.Close()
	mem := network.NewMemory()
	defer mem.Close()
	listener, err := mem.Listen("ox")
	if err != nil {
		t.Fatal(err)
	}
	server, err := NewServer(listener, hub)
	if err != nil {
		t.Fatal(err)
	}
	server.RegisterActions(&fakeActions{reloadAgents: 3})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = server.Serve(ctx) }()
	t.Cleanup(func() { _ = server.Shutdown(nil) }) //nolint:staticcheck // nil waits on the server's bounded shutdown timeout
	conn, err := mem.Dial(ctx, "ox")
	if err != nil {
		t.Fatal(err)
	}
	client := NewClient(conn)
	defer client.Close()
	callCtx, callCancel := context.WithTimeout(ctx, 2*time.Second)
	defer callCancel()
	agents, err := client.Reload(callCtx)
	if err != nil {
		t.Fatalf("Reload() error = %v", err)
	}
	if agents != 3 {
		t.Fatalf("Reload() agents = %d, want 3", agents)
	}
}

func TestShouldListSkillsThroughActionsRPC(t *testing.T) {
	hub := New()
	defer hub.Close()
	mem := network.NewMemory()
	defer mem.Close()
	listener, err := mem.Listen("ox")
	if err != nil {
		t.Fatal(err)
	}
	server, err := NewServer(listener, hub)
	if err != nil {
		t.Fatal(err)
	}
	actions := &fakeActions{skills: []protocol.Skill{
		{Name: "teach-me", Description: "explain a concept"},
	}}
	server.RegisterActions(actions)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = server.Serve(ctx) }()
	t.Cleanup(func() { _ = server.Shutdown(nil) }) //nolint:staticcheck // nil waits on the server's bounded shutdown timeout
	conn, err := mem.Dial(ctx, "ox")
	if err != nil {
		t.Fatal(err)
	}
	client := NewClient(conn)
	defer client.Close()
	callCtx, callCancel := context.WithTimeout(ctx, 2*time.Second)
	defer callCancel()
	skills, err := client.Skills(callCtx, "agent-1")
	if err != nil {
		t.Fatalf("Skills() error = %v", err)
	}
	if actions.agentID != "agent-1" {
		t.Fatalf("skills agent = %q, want agent-1", actions.agentID)
	}
	if len(skills) != 1 || skills[0].Name != "teach-me" || skills[0].Description != "explain a concept" {
		t.Fatalf("skills = %+v, want teach-me", skills)
	}
}

func TestShouldSearchMentionsThroughActionsRPC(t *testing.T) {
	hub := New()
	defer hub.Close()
	mem := network.NewMemory()
	defer mem.Close()
	listener, err := mem.Listen("ox")
	if err != nil {
		t.Fatal(err)
	}
	server, err := NewServer(listener, hub)
	if err != nil {
		t.Fatal(err)
	}
	actions := &fakeActions{mentions: []protocol.MentionFile{{Path: "cmd/ox/main.go"}}}
	server.RegisterActions(actions)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = server.Serve(ctx) }()
	t.Cleanup(func() { _ = server.Shutdown(nil) }) //nolint:staticcheck // nil waits on the server's bounded shutdown timeout
	conn, err := mem.Dial(ctx, "ox")
	if err != nil {
		t.Fatal(err)
	}
	client := NewClient(conn)
	defer client.Close()
	callCtx, callCancel := context.WithTimeout(ctx, 2*time.Second)
	defer callCancel()
	files, err := client.Mentions(callCtx, "agent-1", "om", 5)
	if err != nil {
		t.Fatalf("Mentions() error = %v", err)
	}
	if actions.agentID != "agent-1" || actions.mentionQuery != "om" {
		t.Fatalf("mentions got agent %q query %q, want agent-1 and om", actions.agentID, actions.mentionQuery)
	}
	if len(files) != 1 || files[0].Path != "cmd/ox/main.go" {
		t.Fatalf("mentions = %+v, want cmd/ox/main.go", files)
	}
}

func TestShouldRouteLateTTRPCResponsesThroughTheOxLogger(t *testing.T) {
	hub := New()
	defer hub.Close()
	mem := network.NewMemory()
	defer mem.Close()
	listener, err := mem.Listen("ox")
	if err != nil {
		t.Fatal(err)
	}
	server, err := NewServer(listener, hub)
	if err != nil {
		t.Fatal(err)
	}
	server.RegisterActions(&fakeActions{mentionDelay: 120 * time.Millisecond})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = server.Serve(ctx) }()
	t.Cleanup(func() { _ = server.Shutdown(nil) }) //nolint:staticcheck // nil waits on the server's bounded shutdown timeout
	conn, err := mem.Dial(ctx, "ox")
	if err != nil {
		t.Fatal(err)
	}
	client := NewClient(conn)
	defer client.Close()

	previous := logger.GetLevel()
	logger.SetLevel(logger.LevelWarn)
	t.Cleanup(func() { logger.SetLevel(previous) })
	log.SetOutput(io.Discard)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	records := make(chan string, 8)
	stop := logger.Observe(func(_, scope, message string) {
		if scope == "ttrpc" {
			records <- message
		}
	})
	defer stop()

	callCtx, callCancel := context.WithTimeout(ctx, 20*time.Millisecond)
	defer callCancel()
	if _, err := client.Mentions(callCtx, "agent-1", "q", 5); err == nil {
		t.Fatal("Mentions() error = nil, want deadline exceeded")
	}
	select {
	case got := <-records:
		if !strings.Contains(got, "inactive stream") {
			t.Fatalf("ttrpc log = %q, want inactive stream", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no ttrpc log observed after the late response")
	}
}
