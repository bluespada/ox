package transport

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/bluespada/ox/internal/network"
	"github.com/bluespada/ox/internal/protocol"
)

func startActionsServer(t *testing.T, actions Actions) func(context.Context) *Client {
	t.Helper()
	hub := New()
	t.Cleanup(hub.Close)
	mem := network.NewMemory()
	t.Cleanup(mem.Close)
	listener, err := mem.Listen("ox")
	if err != nil {
		t.Fatal(err)
	}
	server, err := NewServer(listener, hub)
	if err != nil {
		t.Fatal(err)
	}
	server.RegisterActions(actions)
	ctx, cancel := context.WithCancel(context.Background())
	go func() { _ = server.Serve(ctx) }()
	t.Cleanup(func() {
		cancel()
		_ = server.Shutdown(context.TODO()) //nolint:staticcheck // nil waits on the server's bounded shutdown timeout
	})
	return func(dialCtx context.Context) *Client {
		conn, err := mem.Dial(dialCtx, "ox")
		if err != nil {
			t.Fatal(err)
		}
		client := NewClient(conn)
		t.Cleanup(func() { _ = client.Close() })
		return client
	}
}

func TestShouldSpawnThroughActionsRPC(t *testing.T) {
	fake := &fakeActions{}
	dial := startActionsServer(t, fake)
	callCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	ref, err := dial(callCtx).Spawn(callCtx, "parent-1", true, "focus")

	if err != nil {
		t.Fatalf("Spawn() error = %v", err)
	}
	if fake.sessionID != "parent-1" || !fake.spawned || fake.spawnSystem != "focus" {
		t.Fatalf("server saw parent=%q ephemeral=%t system=%q, want parent-1 ephemeral focus", fake.sessionID, fake.spawned, fake.spawnSystem)
	}
	want := protocol.AgentRef{SessionID: "spawned-child"}
	if !reflect.DeepEqual(ref, want) {
		t.Fatalf("Spawn() = %+v, want %+v", ref, want)
	}
}

func TestShouldCloseAnAgentThroughActionsRPC(t *testing.T) {
	fake := &fakeActions{}
	dial := startActionsServer(t, fake)
	callCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	if err := dial(callCtx).CloseAgent(callCtx, "child-1"); err != nil {
		t.Fatalf("CloseAgent() error = %v", err)
	}

	if fake.sessionID != "child-1" || !fake.closed {
		t.Fatalf("server saw session=%q closed=%t, want child-1 closed", fake.sessionID, fake.closed)
	}
}
