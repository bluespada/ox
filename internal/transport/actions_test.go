package transport

import (
	"context"
	"testing"
	"time"

	"github.com/bluespada/ox/internal/network"
	"github.com/bluespada/ox/internal/protocol"
)

type fakeActions struct {
	agentID   string
	sessionID string
	text      string
	err       error
	items     []protocol.TranscriptItem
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
	t.Cleanup(func() { _ = server.Shutdown(nil) })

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
	t.Cleanup(func() { _ = server.Shutdown(nil) })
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
	t.Cleanup(func() { _ = server.Shutdown(nil) })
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
