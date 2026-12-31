package threads

import (
	"testing"

	"github.com/bluespada/ranch/pkg/rentest"

	tuistate "github.com/bluespada/ox/internal/tui/state"
)

func TestShouldGroupInnerCallsIntoTheTrailingToolRowWhenACallStarts(t *testing.T) {
	pane := New()
	pane.StartTool("codemode", "{}")
	pane.StartCall("shell", `{"command":"ls"}`)
	pane.FinishCall("shell", "out", "", 30)

	items := pane.Snapshot()
	if len(items) != 1 || items[0].Kind != KindTool || items[0].Calls == nil {
		t.Fatalf("items = %+v, want one grouped tool row", items)
	}
	calls := items[0].Calls.Calls
	if len(calls) != 2 || calls[0].Name != "codemode" || calls[1].Name != "shell" {
		t.Fatalf("calls = %+v, want codemode then shell", calls)
	}
	if calls[1].Running || calls[1].Failed || calls[1].Text != "out" || calls[1].DurationMs != 30 {
		t.Fatalf("shell call = %+v, want finished with result out and 30ms", calls[1])
	}
}

func TestShouldKeepTheGroupRunningWhileOneCallStillRuns(t *testing.T) {
	pane := New()
	pane.StartTool("codemode", "{}")
	pane.StartCall("shell", "{}")
	pane.StartCall("read", "{}")
	pane.FinishCall("shell", "out", "", 10)

	items := pane.Snapshot()
	if len(items) != 1 || !items[0].Running {
		t.Fatalf("items = %+v, want the group still running", items)
	}
}

func TestShouldRenderRunningHeaderWhenACallIsStillRunning(t *testing.T) {
	pane := New(Item{Kind: KindTool, Name: "shell", Args: `{"command":"ls"}`, Running: true, Calls: &CallGroup{Calls: []Call{
		{Name: "shell", Args: `{"command":"ls"}`, Running: true},
	}}})
	h := rentest.Render(t, pane, rentest.Size{Width: 80, Height: 6})
	defer h.Close()

	if !waitHeader(h, "• Running Shell (ctrl+o to expand)") {
		t.Fatalf("screen = %q, want the running header with the command", h.Text())
	}
}

func TestShouldRenderDoneGroupHeaderWithDiffTotals(t *testing.T) {
	pane := New(Item{Kind: KindTool, Calls: &CallGroup{Calls: []Call{
		{Name: "read", Args: `{"path":"a.go"}`},
		{Name: "edit", Args: `{"path":"a.go","oldText":"old","newText":"new\nnew2"}`},
	}}})
	h := rentest.Render(t, pane, rentest.Size{Width: 80, Height: 6})
	defer h.Close()

	if !waitHeader(h, "• Ran Read, Edit · 2 calls (ctrl+o to expand)") {
		t.Fatalf("screen = %q, want the ran header with diff totals", h.Text())
	}
}

func TestShouldDrawTreeLinesForEachCallWhenGroupExpanded(t *testing.T) {
	pane := New(Item{Kind: KindTool, Calls: &CallGroup{Calls: []Call{
		{Name: "shell", Args: `{"command":"ls"}`, DurationMs: 30},
		{Name: "read", Args: `{"path":"a.go"}`, Failed: true, Text: "missing", DurationMs: 1500},
	}}})
	prev := tuistate.View.Get()
	tuistate.View.Set(tuistate.ViewState{ToolsExpanded: true})
	defer tuistate.View.Set(prev)
	h := rentest.Render(t, pane, rentest.Size{Width: 80, Height: 8})
	defer h.Close()

	screen := h.Text()
	if !h.WaitText("├ Shell ls · 30ms") {
		t.Fatalf("screen = %q, want the first call on a tree branch", screen)
	}
	if !h.WaitText("└ Read a.go · 1 line · missing · 1.5s") {
		t.Fatalf("screen = %q, want the last call on the closing branch", screen)
	}
}

func TestShouldHideTheCodemodeWrapperInAGroupHeader(t *testing.T) {
	pane := New(Item{Kind: KindTool, Name: "codemode", Calls: &CallGroup{Calls: []Call{
		{Name: "codemode", Args: `{"code":"await shell('ls')"}`},
		{Name: "shell", Args: `{"command":"ls"}`},
	}}})
	h := rentest.Render(t, pane, rentest.Size{Width: 80, Height: 6})
	defer h.Close()

	if !waitHeader(h, "• Ran Shell (ctrl+o to expand)") {
		t.Fatalf("screen = %q, want only the invoked function in the header", h.Text())
	}
}
