package transport

import (
	"context"
	"testing"

	"github.com/bluespada/ox/internal/network"
	"github.com/bluespada/ox/internal/protocol"
)

func TestShouldCarryTokenAndAuthURLThroughTheMCPRPC(t *testing.T) {
	hub := New()
	defer hub.Close()
	mem := network.NewMemory()
	defer mem.Close()
	listener, err := mem.Listen("ox")
	if err != nil {
		t.Fatal(err)
	}
	fake := &fakeActions{mcpServers: []protocol.MCPServerSummary{{Name: "remote", Status: "signing-in", AuthURL: "https://auth.test/x"}}}
	server, err := NewServer(listener, hub)
	if err != nil {
		t.Fatal(err)
	}
	server.RegisterActions(fake)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = server.Serve(ctx) }()
	conn, err := mem.Dial(ctx, "ox")
	if err != nil {
		t.Fatal(err)
	}
	client := NewClient(conn)
	defer client.Close()
	if err := client.MCPActionToken(context.Background(), "s1", "remote", protocol.MCPActionSetToken, "", "tok-1", false); err != nil {
		t.Fatal(err)
	}
	if fake.mcpToken != "tok-1" || fake.mcpAction != "set_token" {
		t.Fatalf("token=%q action=%q, want tok-1 set_token", fake.mcpToken, fake.mcpAction)
	}
	list, err := client.MCP(context.Background(), "s1")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].AuthURL != "https://auth.test/x" {
		t.Fatalf("list = %+v, want auth url carried", list)
	}
}

func TestShouldCarryAddSpecThroughTheMCPRPC(t *testing.T) {
	hub := New()
	defer hub.Close()
	mem := network.NewMemory()
	defer mem.Close()
	listener, err := mem.Listen("ox")
	if err != nil {
		t.Fatal(err)
	}
	fake := &fakeActions{}
	server, err := NewServer(listener, hub)
	if err != nil {
		t.Fatal(err)
	}
	server.RegisterActions(fake)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = server.Serve(ctx) }()
	conn, err := mem.Dial(ctx, "ox")
	if err != nil {
		t.Fatal(err)
	}
	client := NewClient(conn)
	defer client.Close()
	spec := protocol.MCPAddSpec{Name: "added", URL: "https://added.test/mcp", Enabled: true, DeferredAll: true}
	if err := client.MCPAdd(context.Background(), "s1", spec); err != nil {
		t.Fatal(err)
	}
	if fake.mcpAdd.Name != "added" || fake.mcpAdd.URL != "https://added.test/mcp" {
		t.Fatalf("add = %+v, want added spec", fake.mcpAdd)
	}
}
