package mcp

import (
	"context"
	"testing"

	"github.com/bluespada/ox/internal/config"
)

func TestShouldPublishToolsWithDeferredFlagsWhenConnected(t *testing.T) {
	session, cancel := fakeServer(t)
	defer cancel()
	conn := func(context.Context, *config.MCPServer, map[string]string, func()) (TransportPair, error) {
		return TransportPair{Session: session}, nil
	}
	m := NewManager(Options{Connector: conn})
	m.Start(context.Background(), config.MCPResult{Servers: []config.MCPServer{{
		Name: "fake", Transport: config.TransportStdio, Command: "/bin/true", Enabled: true,
		DeferredAll: true, DeferredTools: map[string]bool{"search": false},
	}}})
	defer m.Close()

	states := waitState(t, m, func(s []ServerState) bool { return len(s) == 1 && s[0].Status == StatusConnected })
	if len(states[0].Tools) != 3 {
		t.Fatalf("tools = %+v, want 3 tools", states[0].Tools)
	}
	if got := states[0].Tools[0]; got != (ToolSummary{Name: "boom", Description: "Tool boom exposed by the fake MCP server.", Deferred: true}) {
		t.Fatalf("tools[0] = %+v, want boom deferred", got)
	}
	if got := states[0].Tools[1]; got != (ToolSummary{Name: "echo", Description: "Echo text back", Deferred: true}) {
		t.Fatalf("tools[1] = %+v, want echo deferred", got)
	}
	if got := states[0].Tools[2]; got != (ToolSummary{Name: "search", Description: "Tool search exposed by the fake MCP server.", Deferred: false}) {
		t.Fatalf("tools[2] = %+v, want search direct", got)
	}
}

func TestShouldPublishNoToolsWhenServerDisabled(t *testing.T) {
	m := NewManager(Options{Connector: func(context.Context, *config.MCPServer, map[string]string, func()) (TransportPair, error) {
		return TransportPair{}, nil
	}})
	m.Start(context.Background(), config.MCPResult{Servers: []config.MCPServer{{
		Name: "off", Transport: config.TransportStdio, Command: "/bin/true", Enabled: false,
	}}})
	defer m.Close()

	states := m.States()
	if len(states) != 1 || len(states[0].Tools) != 0 {
		t.Fatalf("states = %+v, want one disabled server with no tools", states)
	}
}
