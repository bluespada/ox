package tui

import (
	"context"
	"testing"
	"time"

	"github.com/bluespada/ranch"

	"github.com/bluespada/ox/internal/protocol"
	tuistate "github.com/bluespada/ox/internal/tui/state"
)

// pauseBetweenEsc simulates the gap between two real key presses, past the
// duplicate-Esc window so the next Esc counts as a fresh press.
func pauseBetweenEsc() { time.Sleep(escGracePeriod + 20*time.Millisecond) }

func mcpFixture(t *testing.T) *App {
	t.Helper()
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
	t.Cleanup(cancel)
	app.subscribe(ctx)
	waitFor(t, "attach", func() bool { return app.sessionID() == "session-1" })
	app.execCommand(protocol.TopicMCPPicker, "")
	waitFor(t, "list rows", func() bool { return len(tuistate.MCP.Get().Rows) == 1 })
	return app
}

// Esc walks back the pages the user descended through: the tools page opened
// from Deferred returns to Deferred, one opened from the server page returns
// there, and only Esc on the first page closes the picker.
func TestShouldWalkBackTheMCPPageTrailOnEscape(t *testing.T) {
	cases := []struct {
		name  string
		rows  []int
		pages []int
	}{
		{"tools from the server page", []int{1}, []int{tuistate.MCPPageServer, tuistate.MCPPageList}},
		{"tools from the deferred page", []int{2, 2}, []int{tuistate.MCPPageDeferred, tuistate.MCPPageServer, tuistate.MCPPageList}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			app := mcpFixture(t)
			key := func(k ranch.KeyCode) { app.handleKey(ranch.Key{Code: k}) }
			key(ranch.KeyEnter)
			for _, sel := range tc.rows {
				app.shell.MCP.Select(sel)
				key(ranch.KeyEnter)
			}
			if got := tuistate.MCP.Get().Page; got != tuistate.MCPPageTools {
				t.Fatalf("page = %d, want the tools page", got)
			}
			for i, want := range tc.pages {
				// Space the presses like a person, past the duplicate-press
				// window, so each one is its own intentional Esc.
				pauseBetweenEsc()
				key(ranch.KeyEsc)
				got := tuistate.MCP.Get()
				if !got.Open {
					t.Fatalf("Esc %d closed the picker, want page %d", i+1, want)
				}
				if got.Page != want {
					t.Fatalf("Esc %d page = %d, want %d", i+1, got.Page, want)
				}
			}
			pauseBetweenEsc()
			key(ranch.KeyEsc)
			if tuistate.MCP.Get().Open {
				t.Fatal("Esc on the list page did not close the picker")
			}
		})
	}
}

// Esc cancels a pending Disable/Remove prompt before it leaves the page.
func TestShouldCancelAPendingMCPConfirmBeforeLeavingThePage(t *testing.T) {
	app := mcpFixture(t)
	key := func(k ranch.KeyCode) { app.handleKey(ranch.Key{Code: k}) }
	key(ranch.KeyEnter)
	app.shell.MCP.Select(3)
	key(ranch.KeyEnter)
	if !tuistate.MCP.Get().Confirm {
		t.Fatal("the confirm prompt was not armed")
	}
	key(ranch.KeyEsc)
	got := tuistate.MCP.Get()
	if got.Confirm {
		t.Fatal("Esc did not cancel the pending confirmation")
	}
	if !got.Open || got.Page != tuistate.MCPPageServer {
		t.Fatalf("Esc on a pending confirmation left open=%v page=%d, want the server page still open", got.Open, got.Page)
	}
}
