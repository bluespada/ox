package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/bluespada/ox/internal/protocol"
	tuistate "github.com/bluespada/ox/internal/tui/state"
	"github.com/bluespada/ranch"
)

func TestShouldParseAddWithURLWhenParseMCPAddArgs(t *testing.T) {
	spec, err := parseMCPAddArgs([]string{"added", "--url", "https://added.test/mcp"})
	if err != nil {
		t.Fatal(err)
	}
	if spec.Name != "added" || spec.URL != "https://added.test/mcp" || !spec.Enabled {
		t.Fatalf("spec = %+v, want added url enabled", spec)
	}
}

func TestShouldParseAddWithCommandWhenParseMCPAddArgs(t *testing.T) {
	spec, err := parseMCPAddArgs([]string{"local", "--", "uvx", "server"})
	if err != nil {
		t.Fatal(err)
	}
	if spec.Command != "uvx" || len(spec.Args) != 1 || spec.Args[0] != "server" {
		t.Fatalf("spec = %+v, want uvx server", spec)
	}
}

func TestShouldRejectAddWithBothURLAndCommandWhenParseMCPAddArgs(t *testing.T) {
	if _, err := parseMCPAddArgs([]string{"x", "--url", "https://x.test", "--", "run"}); err == nil {
		t.Fatal("want both url and command error")
	}
}

func TestShouldShowSignInAndTokenRowsForHTTPServer(t *testing.T) {
	rows, _ := buildServerRows([]protocol.MCPServerSummary{{Name: "remote", Status: "needs-auth", Enabled: true, Transport: "http", File: ".ox/mcp.json"}}, "remote")
	found := map[string]bool{}
	for _, r := range rows {
		found[r.Kind] = true
	}
	if !found["signin"] || !found["token"] || !found["remove"] {
		t.Fatalf("rows = %+v, want signin token remove", rows)
	}
}

func TestShouldHideSignInRowsForStdioServer(t *testing.T) {
	rows, _ := buildServerRows([]protocol.MCPServerSummary{{Name: "local", Status: "failed", Enabled: true, Transport: "stdio", File: ".ox/mcp.json"}}, "local")
	for _, r := range rows {
		if r.Kind == "signin" || r.Kind == "token" {
			t.Fatalf("rows = %+v, want no auth rows for stdio", rows)
		}
	}
}

func TestShouldSendSignInActionOnEnter(t *testing.T) {
	resetMCP(t)
	mem, hub, server := startTestServer(t)
	fake := newPoolFake()
	fake.useHub(hub)
	fake.mcpServers = []protocol.MCPServerSummary{{Name: "remote", Status: "needs-auth", Enabled: true, Transport: "http", File: ".ox/mcp.json"}}
	server.RegisterActions(fake)
	app := NewTUI(&Options{Dial: testDialer(mem)})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	app.subscribe(ctx)
	waitFor(t, "attach", func() bool { return app.sessionID() == "session-1" })
	app.execCommand(protocol.TopicMCPPicker, "")
	waitFor(t, "list", func() bool { return len(tuistate.MCP.Get().All) == 1 })
	app.handleKey(ranch.Key{Code: ranch.KeyEnter})
	app.handleKey(ranch.Key{Code: ranch.KeyEnter})
	waitFor(t, "sign-in action", func() bool { return len(fake.mcpActionList()) == 1 })
	if got := fake.mcpActionList()[0]; !strings.Contains(got, "sign_in") {
		t.Fatalf("actions = %v, want sign_in", fake.mcpActionList())
	}
}

func TestShouldSendRemoveOnlyAfterConfirmOnEnter(t *testing.T) {
	resetMCP(t)
	mem, hub, server := startTestServer(t)
	fake := newPoolFake()
	fake.useHub(hub)
	fake.mcpServers = []protocol.MCPServerSummary{{Name: "docs", Status: "connected", Enabled: true, File: ".ox/mcp.json"}}
	server.RegisterActions(fake)
	app := NewTUI(&Options{Dial: testDialer(mem)})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	app.subscribe(ctx)
	waitFor(t, "attach", func() bool { return app.sessionID() == "session-1" })
	app.execCommand(protocol.TopicMCPPicker, "")
	waitFor(t, "list", func() bool { return len(tuistate.MCP.Get().All) == 1 })
	app.handleKey(ranch.Key{Code: ranch.KeyEnter})
	for i := 0; i < 5; i++ {
		app.handleKey(ranch.Key{Code: ranch.KeyDown})
	}
	app.handleKey(ranch.Key{Code: ranch.KeyEnter})
	if len(fake.mcpActionList()) != 0 {
		t.Fatalf("actions = %v, want none before confirm", fake.mcpActionList())
	}
	app.handleKey(ranch.Key{Code: ranch.KeyEnter})
	waitFor(t, "remove action", func() bool { return len(fake.mcpActionList()) == 1 })
	if got := fake.mcpActionList()[0]; !strings.Contains(got, "remove") {
		t.Fatalf("actions = %v, want remove", fake.mcpActionList())
	}
}

func BenchmarkParseMCPAddArgs(b *testing.B) {
	for i := 0; i < b.N; i++ {
		_, _ = parseMCPAddArgs([]string{"x", "--url", "https://x.test/mcp"})
	}
}
