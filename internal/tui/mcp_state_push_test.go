package tui

import (
	"testing"

	"github.com/bluespada/ranch"

	"github.com/bluespada/ox/internal/protocol"
	tuistate "github.com/bluespada/ox/internal/tui/state"
)

// applyMCPState is the push sink: a snapshot replaces All, clears Loading and
// Error, and rebuilds rows for the open page.
func TestShouldApplyPushedMCPStateAndRebuildRows(t *testing.T) {
	resetMCP(t)
	previous := tuistate.MCP.Get()
	t.Cleanup(func() { tuistate.MCP.Set(previous) })
	tuistate.MCP.Set(tuistate.MCPState{
		Open:    true,
		Page:    tuistate.MCPPageList,
		Loading: true,
		Error:   "fetch timeout",
		All:     []protocol.MCPServerSummary{{Name: "stale", Status: "connecting"}},
	})
	app := NewTUI(&Options{})
	app.applyMCPState([]protocol.MCPServerSummary{
		{Name: "docs", Status: "connected", ToolCount: 2, Enabled: true},
		{Name: "exa", Status: "needs-auth", Enabled: true},
	})
	st := tuistate.MCP.Get()
	if st.Loading {
		t.Fatal("Loading stayed true after a pushed snapshot")
	}
	if st.Error != "" {
		t.Fatalf("Error = %q, want cleared by the push", st.Error)
	}
	if len(st.All) != 2 || st.All[0].Name != "docs" {
		t.Fatalf("All = %+v, want the pushed two servers", st.All)
	}
	if len(st.Rows) != 2 {
		t.Fatalf("Rows = %+v, want the list rebuilt from the push", st.Rows)
	}
	// needs-attention servers sort first.
	if st.Rows[0].Label != "exa" {
		t.Fatalf("Rows[0] = %q, want exa first under the attention header", st.Rows[0].Label)
	}
}

// A pushed snapshot on the server page rebuilds rows for that page, not the list.
func TestShouldRebuildCurrentMCPPageOnPush(t *testing.T) {
	resetMCP(t)
	previous := tuistate.MCP.Get()
	t.Cleanup(func() { tuistate.MCP.Set(previous) })
	tuistate.MCP.Set(tuistate.MCPState{
		Open:   true,
		Page:   tuistate.MCPPageServer,
		Server: "docs",
		All:    []protocol.MCPServerSummary{{Name: "docs", Status: "connecting", Enabled: true}},
	})
	app := NewTUI(&Options{})
	app.applyMCPState([]protocol.MCPServerSummary{
		{Name: "docs", Status: "connected", ToolCount: 3, Enabled: true, File: ".ox/mcp.json",
			Tools: []protocol.MCPToolSummary{{Name: "ping"}}},
	})
	st := tuistate.MCP.Get()
	if st.Page != tuistate.MCPPageServer || st.Server != "docs" {
		t.Fatalf("state = %+v, want to stay on the docs server page", st)
	}
	var kinds []string
	for _, r := range st.Rows {
		kinds = append(kinds, r.Kind)
	}
	if len(st.Rows) == 0 {
		t.Fatal("no rows rebuilt for the pushed state")
	}
	// A connected http server offers Reconnect, Tools, Deferred, Disable, Remove
	// and no Sign in row.
	for _, k := range kinds {
		if k == "signin" {
			t.Fatalf("rows = %v, want no signin row once connected", kinds)
		}
	}
}

// The push reaches the tee through the normal envelope path.
func TestShouldApplyMCPStateFromEnvelope(t *testing.T) {
	resetMCP(t)
	tuistate.MCP.Set(tuistate.MCPState{Open: true, Page: tuistate.MCPPageList})
	app := NewTUI(&Options{})
	env := (&protocol.Envelope{
		Channel: protocol.ChannelAgent,
		Topic:   protocol.TopicMCPState,
	}).Marshal(protocol.TurnEvent{
		Topic: protocol.TopicMCPState,
		MCP:   []protocol.MCPServerSummary{{Name: "docs", Status: "connected", ToolCount: 1, Enabled: true}},
	})
	app.handleEnvelope(&env)
	if got := len(tuistate.MCP.Get().Rows); got != 1 {
		t.Fatalf("rows = %d, want 1 after the TopicMCPState envelope", got)
	}
}

// A single Enter on the list page opens the selected server the first time,
// including right after reopening the picker with cached rows. The picker is
// opened with no client, so the refetch cannot mask a missing row rebuild.
func TestShouldOpenServerWithOneEnterAfterReopen(t *testing.T) {
	resetMCP(t)
	cached := []protocol.MCPServerSummary{{Name: "docs", Status: "connected", ToolCount: 1, Enabled: true, File: ".ox/mcp.json"}}
	tuistate.MCP.Set(tuistate.MCPState{
		Open:   true,
		Page:   tuistate.MCPPageList,
		Server: "docs",
		All:    cached,
	})
	app := NewTUI(&Options{})

	// Close clears the rows but keeps the cache, the same as Esc on the list.
	app.closeMCP()
	if got := tuistate.MCP.Get(); len(got.Rows) != 0 || len(got.All) != 1 {
		t.Fatalf("after close: rows=%d all=%d, want rows cleared and cache kept", len(got.Rows), len(got.All))
	}

	app.openMCP("")
	if got := tuistate.MCP.Get(); len(got.Rows) != 1 {
		t.Fatalf("after reopen: rows=%d, want the cached list rebuilt", len(got.Rows))
	}
	app.handleKey(ranch.Key{Code: ranch.KeyEnter})
	if got := tuistate.MCP.Get(); got.Page != tuistate.MCPPageServer || got.Server != "docs" {
		t.Fatalf("state = %+v, want the docs server page after one Enter on a reopened picker", got)
	}
}
