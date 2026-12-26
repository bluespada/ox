package transport

import (
	"context"
	"testing"
	"time"

	"github.com/bluespada/ox/internal/network"
)

type fakeActions struct {
	agentID   string
	sessionID string
	text      string
	err       error
}

func (f *fakeActions) SubmitInput(_ context.Context, agentID, sessionID, text string) (uint64, error) {
	f.agentID, f.sessionID, f.text = agentID, sessionID, text
	return 42, f.err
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
