package mcp

import (
	"strings"
	"testing"

	"github.com/bluespada/ranch/pkg/rentest"

	"github.com/bluespada/ox/internal/protocol"
	tuistate "github.com/bluespada/ox/internal/tui/state"
)

func withStore(t *testing.T, state tuistate.MCPState) {
	t.Helper()
	previous := tuistate.MCP.Get()
	t.Cleanup(func() { tuistate.MCP.Set(previous) })
	tuistate.MCP.Set(state)
}

func TestShouldRenderServersGroupedWithAttentionFirst(t *testing.T) {
	withStore(t, tuistate.MCPState{Open: true, Page: tuistate.MCPPageList, Header: []string{"Needs attention", ""}, All: []protocol.MCPServerSummary{
		{Name: "filesystem", Status: "connected", ToolCount: 12, Enabled: true, DeferredAll: true, File: ".ox/mcp.json"},
		{Name: "radius", Status: "needs-auth", AuthMethod: "oauth", Enabled: true, File: "~/.ox/mcp.json"},
		{Name: "chrome", Status: "disabled", Enabled: false, File: "~/.ox/mcp.json"},
	}, Rows: []tuistate.MCPRow{
		{Label: "radius", Detail: "needs-auth · oauth · ~/.ox/mcp.json", Kind: "server"},
		{Label: "filesystem", Detail: "connected · 12 tools · deferred · .ox/mcp.json", Kind: "server"},
		{Label: "chrome", Detail: "disabled · ~/.ox/mcp.json", Kind: "server"},
	}})
	h := rentest.Render(t, New(), rentest.Size{Width: 80, Height: 12})
	defer h.Close()

	if !h.WaitText("Needs attention") {
		t.Fatalf("screen = %q, want the attention heading", h.Text())
	}
	text := h.Text()
	if strings.Contains(text, "MCP servers") {
		t.Fatalf("screen = %q, want no panel title", text)
	}
	lines := h.Lines()
	attention := -1
	radius := -1
	filesystem := -1
	for i, line := range lines {
		if strings.Contains(line, "Needs attention") {
			attention = i
		}
		if strings.Contains(line, "radius") {
			radius = i
		}
		if strings.Contains(line, "filesystem") {
			filesystem = i
		}
	}
	if attention < 0 || radius < 0 || filesystem < 0 || !(attention < radius && radius < filesystem) {
		t.Fatalf("screen = %q, want heading, radius, then filesystem in order", text)
	}
}

func TestShouldRenderDisabledServerWithOnlyEnable(t *testing.T) {
	withStore(t, tuistate.MCPState{Open: true, Page: tuistate.MCPPageServer, Server: "chrome",
		Header: []string{"disabled · ~/.ox/mcp.json"},
		Rows:   []tuistate.MCPRow{{Label: "Enable", Detail: "saved to ~/.ox/mcp.json", Kind: "enable"}},
	})
	h := rentest.Render(t, New(), rentest.Size{Width: 80, Height: 10})
	defer h.Close()

	if !h.WaitText("Enable") || !h.WaitText("disabled") {
		t.Fatalf("screen = %q, want the fact line and Enable", h.Text())
	}
	if strings.Contains(h.Text(), "Reconnect") || strings.Contains(h.Text(), "Disable") || strings.Contains(h.Text(), "Tools") {
		t.Fatalf("screen = %q, want no other actions for a disabled server", h.Text())
	}
}

func TestShouldRenderDeferredPageWithCurrentChoiceMarked(t *testing.T) {
	withStore(t, tuistate.MCPState{Open: true, Page: tuistate.MCPPageDeferred, Server: "docs",
		Rows: []tuistate.MCPRow{
			{Label: "✓ All tools deferred", Detail: "hidden from prompt, callable in codemode", Kind: "deferred-all"},
			{Label: "None deferred", Detail: "injected into the prompt", Kind: "deferred-none"},
			{Label: "Per tool…", Detail: "2 overrides", Kind: "deferred-tools"},
		},
	})
	h := rentest.Render(t, New(), rentest.Size{Width: 80, Height: 10})
	defer h.Close()

	if !h.WaitText("✓ All tools deferred") || !h.WaitText("Per tool…") {
		t.Fatalf("screen = %q, want the marked choice and the per-tool row", h.Text())
	}
}

func TestShouldRenderToolsWithDeferredAndDirectMarkers(t *testing.T) {
	withStore(t, tuistate.MCPState{Open: true, Page: tuistate.MCPPageTools, Server: "docs",
		Rows: []tuistate.MCPRow{
			{Label: "search_docs", Detail: "deferred · Search the documentation", Kind: "tool", Tool: "search_docs"},
			{Label: "ping", Detail: "direct · Health check", Kind: "tool", Tool: "ping"},
		},
	})
	h := rentest.Render(t, New(), rentest.Size{Width: 80, Height: 10})
	defer h.Close()

	if !h.WaitText("search_docs") || !h.WaitText("deferred") || !h.WaitText("ping") || !h.WaitText("direct") {
		t.Fatalf("screen = %q, want both tool markers", h.Text())
	}
	if strings.Contains(h.Text(), "MCP servers") {
		t.Fatalf("screen = %q, want no panel title", h.Text())
	}
}

func TestShouldRenderEmptyStateWhenNoServersConfigured(t *testing.T) {
	withStore(t, tuistate.MCPState{Open: true, Page: tuistate.MCPPageList})
	h := rentest.Render(t, New(), rentest.Size{Width: 80, Height: 8})
	defer h.Close()

	if !h.WaitText("no MCP servers") {
		t.Fatalf("screen = %q, want the empty state", h.Text())
	}
	if !h.WaitText("ox mcp add") {
		t.Fatalf("screen = %q, want the add hint in the empty state", h.Text())
	}
}

func TestShouldHideWhenClosed(t *testing.T) {
	withStore(t, tuistate.MCPState{Open: false})
	if New().Render() != nil {
		t.Fatal("Render() = non-nil, want nil while the picker is closed")
	}
}
