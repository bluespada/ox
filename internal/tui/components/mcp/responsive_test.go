package mcp

import (
	"strings"
	"testing"

	"github.com/bluespada/ranch"
	"github.com/bluespada/ranch/pkg/rentest"

	"github.com/bluespada/ox/internal/protocol"
	tuistate "github.com/bluespada/ox/internal/tui/state"
)

func listState() tuistate.MCPState {
	return tuistate.MCPState{Open: true, Page: tuistate.MCPPageList, All: []protocol.MCPServerSummary{
		{Name: "alphaxiv", Status: "failed", AuthMethod: "oauth", Enabled: true, File: "/home/bluespada/.agents/mcp.json"},
		{Name: "exa", Status: "connected", ToolCount: 4, DeferredAll: true, Enabled: true, File: "/home/bluespada/.agents/mcp.json"},
	}, Rows: []tuistate.MCPRow{
		{Label: "alphaxiv", Detail: "failed · oauth · /home/bluespada/.agents/mcp.json", Kind: "server"},
		{Label: "exa", Detail: "connected · 4 tools · deferred · /home/bluespada/.agents/mcp.json", Kind: "server"},
	}}
}

// One row is one line at every width: a long detail must drop its trailing
// facts instead of wrapping into the row below or pushing the label out.
func TestShouldKeepOneLinePerServerRowAtNarrowWidths(t *testing.T) {
	for _, width := range []int{80, 60, 40, 30, 24} {
		withStore(t, listState())
		h := rentest.Render(t, New(), rentest.Size{Width: width, Height: 10})
		lines := h.Lines()
		h.Close()

		var labels []string
		for _, line := range lines {
			trimmed := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "›"))
			if trimmed == "" {
				continue
			}
			labels = append(labels, trimmed)
		}
		if len(labels) != 2 {
			t.Fatalf("width=%d lines=%q, want exactly two rows, one per server", width, lines)
		}
		if !strings.HasPrefix(labels[0], "alphaxiv") || !strings.HasPrefix(labels[1], "exa") {
			t.Fatalf("width=%d lines=%q, want each row to start with its server name", width, lines)
		}
		for _, line := range lines {
			if ranch.StringWidth(line) > width {
				t.Fatalf("width=%d line=%q overflows the terminal", width, line)
			}
		}
	}
}

// The leading detail facts survive as long as they fit. The trailing config
// path is the first thing to go.
func TestShouldDropTrailingDetailFactsAsWidthShrinks(t *testing.T) {
	withStore(t, listState())
	wide := rentest.Render(t, New(), rentest.Size{Width: 80, Height: 10})
	wideText := wide.Text()
	wide.Close()
	if !strings.Contains(wideText, "/home/bluespada/.agents/mcp.json") {
		t.Fatalf("width=80 screen = %q, want the config path shown when it fits", wideText)
	}

	withStore(t, listState())
	narrow := rentest.Render(t, New(), rentest.Size{Width: 40, Height: 10})
	narrowText := narrow.Text()
	narrow.Close()
	if strings.Contains(narrowText, "/home/bluespada/.agents/mcp.json") {
		t.Fatalf("width=40 screen = %q, want the config path dropped", narrowText)
	}
	if !strings.Contains(narrowText, "failed · oauth") {
		t.Fatalf("width=40 screen = %q, want the leading facts kept", narrowText)
	}
	// Dropping means whole facts go, never half a word followed by an ellipsis.
	if !strings.Contains(narrowText, "connected · 4 tools") || strings.Contains(narrowText, "tool…") {
		t.Fatalf("width=40 screen = %q, want the tool count kept whole", narrowText)
	}
	if strings.Contains(narrowText, "deferred ·") || strings.Contains(narrowText, "deferred…") {
		t.Fatalf("width=40 screen = %q, want the trailing deferred fact dropped whole", narrowText)
	}
}

// A server page header can carry a long URL. It must clip, not wrap into the
// action rows.
func TestShouldClipLongHeaderOnTheServerPage(t *testing.T) {
	withStore(t, tuistate.MCPState{Open: true, Page: tuistate.MCPPageServer, Server: "alphaxiv",
		Header: []string{"alphaxiv · signing-in · https://api.alphaxiv.org/mcp/v1 · /home/bluespada/.agents/mcp.json"},
		Rows: []tuistate.MCPRow{
			{Label: "Reconnect", Kind: "reconnect"},
			{Label: "Disable", Detail: "saved to /home/bluespada/.agents/mcp.json", Kind: "disable"},
		},
	})
	h := rentest.Render(t, New(), rentest.Size{Width: 50, Height: 10})
	text := h.Text()
	h.Close()
	if !strings.Contains(text, "alphaxiv · signing-in") {
		t.Fatalf("screen = %q, want the header shown", text)
	}
	if strings.Contains(text, "mcp.json") {
		t.Fatalf("screen = %q, want the long header clipped before the path", text)
	}
	if !strings.Contains(text, "Reconnect") || !strings.Contains(text, "Disable") {
		t.Fatalf("screen = %q, want both action rows still visible", text)
	}
}
