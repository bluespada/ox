package transport

import (
	"context"
	"testing"
	"time"

	"github.com/bluespada/ox/internal/network"
	"github.com/bluespada/ox/internal/protocol"
)

func dialMCPFixture(t *testing.T, actions *fakeActions) (*Client, context.Context) {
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
	t.Cleanup(cancel)
	go func() { _ = server.Serve(ctx) }()
	t.Cleanup(func() { _ = server.Shutdown(context.TODO()) })
	conn, err := mem.Dial(ctx, "ox")
	if err != nil {
		t.Fatal(err)
	}
	client := NewClient(conn)
	t.Cleanup(func() { _ = client.Close() })
	callCtx, callCancel := context.WithTimeout(ctx, 2*time.Second)
	t.Cleanup(callCancel)
	return client, callCtx
}

func TestShouldCarryToolsAndDeferredOverridesThroughTheMCPRPC(t *testing.T) {
	actions := &fakeActions{mcpServers: []protocol.MCPServerSummary{{
		Name: "docs", Status: "connected", ToolCount: 2, Enabled: true, DeferredAll: true,
		Tools: []protocol.MCPToolSummary{
			{Name: "search", Description: "Search docs", Deferred: true},
			{Name: "ping", Description: "Ping", Deferred: false},
		},
		DeferredTools: map[string]bool{"ping": false},
	}}}
	client, ctx := dialMCPFixture(t, actions)

	got, err := client.MCP(ctx, "session-1")
	if err != nil {
		t.Fatalf("MCP() error = %v", err)
	}
	if len(got) != 1 || got[0].Name != "docs" || got[0].Status != "connected" {
		t.Fatalf("MCP() = %+v, want one connected docs", got)
	}
	if len(got[0].Tools) != 2 || got[0].Tools[0] != (protocol.MCPToolSummary{Name: "search", Description: "Search docs", Deferred: true}) || got[0].Tools[1] != (protocol.MCPToolSummary{Name: "ping", Description: "Ping", Deferred: false}) {
		t.Fatalf("tools = %+v, want search deferred and ping direct", got[0].Tools)
	}
	if len(got[0].DeferredTools) != 1 || got[0].DeferredTools["ping"] != false {
		t.Fatalf("deferredTools = %+v, want ping false", got[0].DeferredTools)
	}
}

func TestShouldCarryNoToolsThroughTheMCPRPCWhenServerHasNone(t *testing.T) {
	actions := &fakeActions{mcpServers: []protocol.MCPServerSummary{{
		Name: "off", Status: "disabled", ToolCount: 0,
	}}}
	client, ctx := dialMCPFixture(t, actions)

	got, err := client.MCP(ctx, "session-1")
	if err != nil {
		t.Fatalf("MCP() error = %v", err)
	}
	if len(got) != 1 || len(got[0].Tools) != 0 || len(got[0].DeferredTools) != 0 {
		t.Fatalf("MCP() = %+v, want one disabled server with no tools", got)
	}
}
