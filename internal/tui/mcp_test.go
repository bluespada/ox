package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/bluespada/ox/internal/tui/components/completion"
	"github.com/bluespada/ranch"
	"github.com/bluespada/ranch/pkg/rentest"

	"github.com/bluespada/ox/internal/protocol"
	tuistate "github.com/bluespada/ox/internal/tui/state"
)

func resetMCP(t *testing.T) {
	t.Helper()
	previous := tuistate.MCP.Get()
	t.Cleanup(func() { tuistate.MCP.Set(previous) })
	tuistate.MCP.Set(tuistate.MCPState{})
}

func TestShouldOpenMCPAndListServersFromTheDaemon(t *testing.T) {
	resetMCP(t)
	mem, hub, server := startTestServer(t)
	fake := newPoolFake()
	fake.useHub(hub)
	fake.mcpServers = []protocol.MCPServerSummary{
		{Name: "docs", Status: "connected", ToolCount: 2, Enabled: true, DeferredAll: true, File: ".ox/mcp.json", Tools: []protocol.MCPToolSummary{{Name: "search", Description: "Search docs", Deferred: true}, {Name: "ping", Description: "Ping", Deferred: false}}},
		{Name: "off", Status: "disabled", Enabled: false, File: "~/.ox/mcp.json"},
	}
	server.RegisterActions(fake)
	app := NewTUI(&Options{Dial: testDialer(mem)})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	app.subscribe(ctx)
	waitFor(t, "attach", func() bool { return app.sessionID() == "session-1" })

	app.execCommand(protocol.TopicMCPPicker, "")
	waitFor(t, "mcp rows", func() bool { return len(tuistate.MCP.Get().Rows) == 2 })

	state := tuistate.MCP.Get()
	if !state.Open || state.Page != tuistate.MCPPageList || len(state.All) != 2 {
		t.Fatalf("state = %+v, want the list page open with both servers", state)
	}
	if fake.mcpCallCount() != 1 {
		t.Fatalf("MCP() called %d times, want 1", fake.mcpCallCount())
	}
}

func TestShouldGoBackOnEscapeFromServerPageAndCloseOnListPage(t *testing.T) {
	resetMCP(t)
	previousView := tuistate.View.Get()
	t.Cleanup(func() { tuistate.View.Set(previousView) })
	tuistate.View.Update(func(s *tuistate.ViewState) { s.PaneClosedMs = 0 })
	app := NewTUI(&Options{})
	tuistate.MCP.Set(tuistate.MCPState{Open: true, Page: tuistate.MCPPageServer, Server: "docs"})

	if !app.handleKey(ranch.Key{Code: ranch.KeyEsc}) {
		t.Fatal("Esc on the server page was not consumed")
	}
	if got := tuistate.MCP.Get(); !got.Open || got.Page != tuistate.MCPPageList {
		t.Fatalf("state after Esc = %+v, want back on the list page still open", got)
	}
	if !app.handleKey(ranch.Key{Code: ranch.KeyEsc}) {
		t.Fatal("Esc on the list page was not consumed")
	}
	if tuistate.MCP.Get().Open {
		t.Fatal("picker still open after Esc on the list page")
	}
}

func TestShouldCoverTheStatusLineWithMCPHints(t *testing.T) {
	resetMCP(t)
	app := NewTUI(&Options{})
	app.execCommand(protocol.TopicMCPPicker, "")
	h := rentest.Render(t, app, rentest.Size{Width: 80, Height: 20})
	defer h.Close()
	if !h.WaitText("manage") {
		t.Fatalf("screen = %q, want the mcp hints in the footer", h.Text())
	}
	app.closeMCP()
	if !h.WaitFor(func() bool { return !strings.Contains(h.Text(), "manage") }) {
		t.Fatalf("screen = %q, want the status line back after closing", h.Text())
	}
}

func TestShouldToggleDeferredOnEnterAndRefetch(t *testing.T) {
	resetMCP(t)
	mem, hub, server := startTestServer(t)
	fake := newPoolFake()
	fake.useHub(hub)
	fake.mcpServers = []protocol.MCPServerSummary{{
		Name: "docs", Status: "connected", ToolCount: 2, Enabled: true, DeferredAll: true, File: ".ox/mcp.json",
		Tools: []protocol.MCPToolSummary{{Name: "ping", Description: "Ping", Deferred: false}, {Name: "search", Description: "Search", Deferred: true}},
	}}
	server.RegisterActions(fake)
	app := NewTUI(&Options{Dial: testDialer(mem)})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	app.subscribe(ctx)
	waitFor(t, "attach", func() bool { return app.sessionID() == "session-1" })

	app.execCommand(protocol.TopicMCPPicker, "")
	waitFor(t, "list rows", func() bool { return len(tuistate.MCP.Get().Rows) == 1 })
	app.handleKey(ranch.Key{Code: ranch.KeyEnter})
	if got := tuistate.MCP.Get(); got.Page != tuistate.MCPPageServer || got.Server != "docs" {
		t.Fatalf("state = %+v, want the docs server page", got)
	}
	// Rows: Reconnect, Tools, Deferred, Disable. Move to Deferred.
	app.handleKey(ranch.Key{Code: ranch.KeyDown})
	app.handleKey(ranch.Key{Code: ranch.KeyDown})
	app.handleKey(ranch.Key{Code: ranch.KeyEnter})
	if got := tuistate.MCP.Get(); got.Page != tuistate.MCPPageDeferred {
		t.Fatalf("state = %+v, want the deferred page", got)
	}
	app.handleKey(ranch.Key{Code: ranch.KeyEnter})
	waitFor(t, "deferred action", func() bool { return len(fake.mcpActionList()) == 1 })
	if fake.mcpActionList()[0] != "docs set_deferred  true" {
		t.Fatalf("actions = %v, want docs set_deferred true", fake.mcpActionList())
	}
}

func TestShouldConfirmDisableBeforeSendingTheAction(t *testing.T) {
	resetMCP(t)
	mem, hub, server := startTestServer(t)
	fake := newPoolFake()
	fake.useHub(hub)
	fake.mcpServers = []protocol.MCPServerSummary{{Name: "docs", Status: "connected", ToolCount: 0, Enabled: true, File: ".ox/mcp.json"}}
	server.RegisterActions(fake)
	app := NewTUI(&Options{Dial: testDialer(mem)})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	app.subscribe(ctx)
	waitFor(t, "attach", func() bool { return app.sessionID() == "session-1" })

	app.execCommand(protocol.TopicMCPPicker, "")
	waitFor(t, "list rows", func() bool { return len(tuistate.MCP.Get().Rows) == 1 })
	app.handleKey(ranch.Key{Code: ranch.KeyEnter})
	app.handleKey(ranch.Key{Code: ranch.KeyDown})
	app.handleKey(ranch.Key{Code: ranch.KeyDown})
	app.handleKey(ranch.Key{Code: ranch.KeyDown})
	app.handleKey(ranch.Key{Code: ranch.KeyEnter})
	if got := tuistate.MCP.Get(); !got.Confirm {
		t.Fatalf("state = %+v, want a pending disable confirmation", got)
	}
	if len(fake.mcpActionList()) != 0 {
		t.Fatalf("actions = %v, want nothing sent before confirmation", fake.mcpActionList())
	}
	app.handleKey(ranch.Key{Code: ranch.KeyEnter})
	waitFor(t, "disable action", func() bool { return len(fake.mcpActionList()) == 1 })
	if fake.mcpActionList()[0] != "docs set_enabled  false" {
		t.Fatalf("actions = %v, want docs set_enabled false", fake.mcpActionList())
	}
}

func TestShouldReconnectDirectlyFromTheSubcommandArg(t *testing.T) {
	resetMCP(t)
	mem, hub, server := startTestServer(t)
	fake := newPoolFake()
	fake.useHub(hub)
	server.RegisterActions(fake)
	app := NewTUI(&Options{Dial: testDialer(mem)})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	app.subscribe(ctx)
	waitFor(t, "attach", func() bool { return app.sessionID() == "session-1" })

	app.execCommand(protocol.TopicMCPPicker, "reconnect docs")
	waitFor(t, "reconnect action", func() bool { return len(fake.mcpActionList()) == 1 })
	if fake.mcpActionList()[0] != "docs reconnect  false" {
		t.Fatalf("actions = %v, want docs reconnect", fake.mcpActionList())
	}
	if tuistate.MCP.Get().Open {
		t.Fatal("picker opened for a direct reconnect subcommand")
	}
}

func TestShouldRejectReconnectWithoutServerName(t *testing.T) {
	resetMCP(t)
	app := NewTUI(&Options{})
	app.execCommand(protocol.TopicMCPPicker, "reconnect")
	if tuistate.MCP.Get().Open {
		t.Fatal("picker opened for a malformed reconnect subcommand")
	}
	if app.shell.MCP == nil {
		t.Fatal("MCP picker missing from shell")
	}
}

func TestShouldCompleteMCPReconnectServers(t *testing.T) {
	resetMCP(t)
	tuistate.MCP.Set(tuistate.MCPState{All: []protocol.MCPServerSummary{
		{Name: "docs", Status: "connected", ToolCount: 2, Enabled: true},
		{Name: "off", Status: "disabled", Enabled: false},
	}})
	app := NewTUI(&Options{})

	got := app.completions.Complete(completion.Query{Sigil: completion.SigilArg, Command: "/mcp", Text: ""})
	if len(got) != 4 {
		t.Fatalf("items = %+v, want reconnect sign-in remove add subcommands", got)
	}
	got = app.completions.Complete(completion.Query{Sigil: completion.SigilArg, Command: "/mcp", Sub: "reconnect", Text: "do"})
	if len(got) != 1 || got[0].Value != "docs" {
		t.Fatalf("items = %+v, want docs matching do", got)
	}
	got = app.completions.Complete(completion.Query{Sigil: completion.SigilArg, Command: "/mcp", Sub: "nope", Text: ""})
	if len(got) != 0 {
		t.Fatalf("items = %+v, want none for an unknown subcommand", got)
	}
}

func TestShouldDetectSecondTokenForMCPCompletion(t *testing.T) {
	q, ok := completion.Detect("/mcp reconnect do", ranch.InputCursor{X: 17})
	if !ok || q.Command != "/mcp" || q.Sub != "reconnect" || q.Text != "do" || q.Start != 15 || q.End != 17 {
		t.Fatalf("query = %+v ok=%v, want /mcp reconnect do at 15:17", q, ok)
	}
	q, ok = completion.Detect("/mcp ", ranch.InputCursor{X: 5})
	if !ok || q.Command != "/mcp" || q.Sub != "" || q.Text != "" {
		t.Fatalf("query = %+v ok=%v, want bare /mcp arg slot", q, ok)
	}
}

func TestShouldToggleOneToolDeferredOnEnter(t *testing.T) {
	resetMCP(t)
	mem, hub, server := startTestServer(t)
	fake := newPoolFake()
	fake.useHub(hub)
	fake.mcpServers = []protocol.MCPServerSummary{{
		Name: "docs", Status: "connected", ToolCount: 2, Enabled: true, DeferredAll: true, File: ".ox/mcp.json",
		Tools: []protocol.MCPToolSummary{{Name: "ping", Description: "Ping", Deferred: false}, {Name: "search", Description: "Search", Deferred: true}},
	}}
	server.RegisterActions(fake)
	app := NewTUI(&Options{Dial: testDialer(mem)})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	app.subscribe(ctx)
	waitFor(t, "attach", func() bool { return app.sessionID() == "session-1" })
	app.execCommand(protocol.TopicMCPPicker, "")
	waitFor(t, "list rows", func() bool { return len(tuistate.MCP.Get().Rows) == 1 })
	app.handleKey(ranch.Key{Code: ranch.KeyEnter})
	app.handleKey(ranch.Key{Code: ranch.KeyDown})
	app.handleKey(ranch.Key{Code: ranch.KeyEnter})
	if got := tuistate.MCP.Get(); got.Page != tuistate.MCPPageTools {
		t.Fatalf("state = %+v, want the tools page", got)
	}
	// Tools sorted by name: ping (direct) first, search (deferred) second.
	app.handleKey(ranch.Key{Code: ranch.KeyEnter})
	waitFor(t, "tool toggle", func() bool { return len(fake.mcpActionList()) == 1 })
	if fake.mcpActionList()[0] != "docs set_deferred ping true" {
		t.Fatalf("actions = %v, want ping deferred true", fake.mcpActionList())
	}
}
