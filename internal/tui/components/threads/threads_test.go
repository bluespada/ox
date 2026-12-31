package threads

import (
	"reflect"
	"strings"
	"testing"

	"github.com/bluespada/ranch/pkg/rentest"

	tuistate "github.com/bluespada/ox/internal/tui/state"
)

func TestShouldRenderUserMessageAssistantMarkdownAndToolRows(t *testing.T) {
	pane := New(
		Item{Kind: KindUser, Text: "hi"},
		Item{Kind: KindAssistant, Text: "## response"},
		Item{Kind: KindTool, Name: "read", Args: "main.go"},
	)
	h := rentest.Render(t, pane, rentest.Size{Width: 80, Height: 24})
	defer h.Close()

	if !h.WaitText("hi") || !h.WaitText("• Read") || !h.WaitText("response") {
		t.Fatalf("screen = %q, want user, tool, and assistant rows", h.Text())
	}
}

func TestShouldRenderTheToolRowAsRanCallsWithExpandHint(t *testing.T) {
	pane := New(Item{Kind: KindTool, Name: "codemode", Args: `{"code":"await read('a'); await shell('ls'); // edit('x')\nawait read('b');"}`})
	h := rentest.Render(t, pane, rentest.Size{Width: 80, Height: 10})
	defer h.Close()

	if !waitHeader(h, "• Ran Read, Shell · 2 calls (ctrl+o to expand)") {
		t.Fatalf("screen = %q, want the functions the codemode call invokes", h.Text())
	}
}

func TestShouldMarkAFailedToolRow(t *testing.T) {
	pane := New(Item{Kind: KindTool, Name: "shell", Args: "false", Failed: true})
	h := rentest.Render(t, pane, rentest.Size{Width: 80, Height: 10})
	defer h.Close()

	if !h.WaitText("• Shell failed") {
		t.Fatalf("screen = %q, want the failed suffix on an errored tool row", h.Text())
	}
}

func TestShouldRenderUserMessageAsMarkdownBehindTheGutterBar(t *testing.T) {
	pane := New(Item{Kind: KindUser, Text: "**bold** `code`"})
	h := rentest.Render(t, pane, rentest.Size{Width: 80, Height: 24})
	defer h.Close()

	if !h.WaitText("bold") || !h.WaitText("code") {
		t.Fatalf("screen = %q, want user markdown text", h.Text())
	}
	if strings.Contains(h.Text(), "**bold**") || strings.Contains(h.Text(), "`code`") {
		t.Fatalf("screen = %q, want the markdown markers rendered away", h.Text())
	}
	if !strings.Contains(h.Text(), "┃ bold code") {
		t.Fatalf("screen = %q, want the gutter bar before the message", h.Text())
	}
}

func TestShouldDrawTheUserGutterBarOnEveryWrappedLine(t *testing.T) {
	pane := New(Item{Kind: KindUser, Text: strings.Repeat("word ", 30)})
	h := rentest.Render(t, pane, rentest.Size{Width: 30, Height: 24})
	defer h.Close()

	if !h.WaitFor(func() bool { return strings.Count(h.Text(), "┃") > 1 }) {
		t.Fatalf("screen = %q, want a bar on every line of the wrapped user message", h.Text())
	}
}

func TestShouldClipTheToolRowAndExpandItOnCtrlO(t *testing.T) {
	previous := tuistate.View.Get()
	t.Cleanup(func() { tuistate.View.Set(previous) })
	pane := New(Item{Kind: KindTool, Name: "codemode", Args: `{"code":"shell('echo ` + strings.Repeat("x", 80) + ` TAIL')"}`})
	h := rentest.Render(t, pane, rentest.Size{Width: 40, Height: 10})
	defer h.Close()

	if !h.WaitText("• Ran Shell") {
		t.Fatalf("screen = %q, want the tool row", h.Text())
	}
	if strings.Contains(h.Text(), "TAIL") {
		t.Fatalf("screen = %q, want the collapsed tool row clipped to one line", h.Text())
	}
	tuistate.View.Update(func(s *tuistate.ViewState) { s.ToolsExpanded = true })
	if !h.WaitText("TAIL") {
		t.Fatalf("screen = %q, want the expanded tool row to show the whole label", h.Text())
	}
}

func TestShouldExpandACompactionRowOnCtrlO(t *testing.T) {
	previous := tuistate.View.Get()
	t.Cleanup(func() { tuistate.View.Set(previous) })
	tuistate.View.Update(func(s *tuistate.ViewState) { s.ToolsExpanded = false })
	pane := New(Item{Kind: KindCompaction, TokensBefore: 100, TokensAfter: 50, Text: "## Goal summary body"})
	h := rentest.Render(t, pane, rentest.Size{Width: 60, Height: 10})
	defer h.Close()

	if !h.WaitText("Compacted from 100") {
		t.Fatalf("screen = %q, want the collapsed compaction header", h.Text())
	}
	if strings.Contains(h.Text(), "Goal summary body") {
		t.Fatalf("screen = %q, want no summary while collapsed", h.Text())
	}
	tuistate.View.Update(func(s *tuistate.ViewState) { s.ToolsExpanded = true })
	if !h.WaitText("Goal summary body") {
		t.Fatalf("screen = %q, want the summary shown after Ctrl+O", h.Text())
	}
}

func TestShouldCollapseSettledReasoningToThoughtSummary(t *testing.T) {
	previous := tuistate.View.Get()
	t.Cleanup(func() { tuistate.View.Set(previous) })
	tuistate.View.Update(func(s *tuistate.ViewState) { s.ShowReasoning = false })
	pane := New(Item{Kind: KindReasoning, Text: "**thinking** here", DurationMs: 12000})
	h := rentest.Render(t, pane, rentest.Size{Width: 80, Height: 24})
	defer h.Close()

	if !h.WaitText("Thought for 12s") {
		t.Fatalf("screen = %q, want the collapsed reasoning summary", h.Text())
	}
	if strings.Contains(h.Text(), "thinking") {
		t.Fatalf("screen = %q, want the reasoning text hidden while collapsed", h.Text())
	}
}

func TestShouldShowReasoningMarkdownWhenExpanded(t *testing.T) {
	previous := tuistate.View.Get()
	t.Cleanup(func() { tuistate.View.Set(previous) })
	tuistate.View.Update(func(s *tuistate.ViewState) { s.ShowReasoning = true })
	pane := New(Item{Kind: KindReasoning, Text: "**thinking** here"})
	h := rentest.Render(t, pane, rentest.Size{Width: 80, Height: 24})
	defer h.Close()

	if !h.WaitText("thinking") || !h.WaitText("here") {
		t.Fatalf("screen = %q, want reasoning markdown text", h.Text())
	}
}

func TestShouldHideStreamingReasoningUntilExpanded(t *testing.T) {
	previous := tuistate.View.Get()
	t.Cleanup(func() { tuistate.View.Set(previous) })
	tuistate.View.Update(func(s *tuistate.ViewState) { s.ShowReasoning = false })
	pane := New()
	h := rentest.Render(t, pane, rentest.Size{Width: 60, Height: 12})
	defer h.Close()

	pane.AppendReasoning("secret thought")
	if !h.WaitText("Thought") {
		t.Fatalf("screen = %q, want the collapsed reasoning row while streaming", h.Text())
	}
	if strings.Contains(h.Text(), "secret thought") {
		t.Fatalf("screen = %q, want streaming reasoning hidden while collapsed", h.Text())
	}
	tuistate.View.Update(func(s *tuistate.ViewState) { s.ShowReasoning = true })
	if !h.WaitText("secret thought") {
		t.Fatalf("screen = %q, want streaming reasoning shown after Ctrl+T", h.Text())
	}
}

func TestShouldPublishAFreshRowsArrayFromEveryWriter(t *testing.T) {
	pane := New(Item{Kind: KindUser, Text: "one"})
	prev := pane.store.Get().Rows
	if prev == nil {
		t.Fatal("initial Rows = nil, want the starting rows")
	}

	pane.Append(Item{Kind: KindUser, Text: "two"})
	if next := pane.store.Get().Rows; &next[0] == &prev[0] {
		t.Fatal("Append reused the previous rows array")
	}
	prev = pane.store.Get().Rows

	pane.StartTool("read", "a")
	if next := pane.store.Get().Rows; &next[0] == &prev[0] {
		t.Fatal("StartTool reused the previous rows array")
	}
	prev = pane.store.Get().Rows

	pane.FinishTool("read", "result", "", 0)
	if next := pane.store.Get().Rows; &next[0] == &prev[0] {
		t.Fatal("FinishTool reused the previous rows array")
	}
	prev = pane.store.Get().Rows

	pane.AppendReasoning("think")
	if next := pane.store.Get().Rows; &next[0] == &prev[0] {
		t.Fatal("AppendReasoning reused the previous rows array")
	}
	prev = pane.store.Get().Rows

	pane.FinishReasoning()
	if next := pane.store.Get().Rows; &next[0] == &prev[0] {
		t.Fatal("FinishReasoning reused the previous rows array")
	}
	prev = pane.store.Get().Rows

	pane.AppendText("answer")
	if next := pane.store.Get().Rows; &next[0] == &prev[0] {
		t.Fatal("AppendText reused the previous rows array")
	}
	prev = pane.store.Get().Rows

	pane.Compact(1, 100, 50, "summary")
	if next := pane.store.Get().Rows; &next[0] == &prev[0] {
		t.Fatal("Compact reused the previous rows array")
	}
	prev = pane.store.Get().Rows

	pane.SetItems([]Item{{Kind: KindNotice, Text: "replayed"}})
	if next := pane.store.Get().Rows; &next[0] == &prev[0] {
		t.Fatal("SetItems reused the previous rows array")
	}
}

func TestShouldKeepStreamedRowsInOrderBeforeAndAfterCommit(t *testing.T) {
	pane := New(Item{Kind: KindUser, Text: "stored"})
	pane.StartTurn("prompt")
	pane.AppendText("answer")

	streaming := []Item{
		{Kind: KindUser, Text: "stored"},
		{Kind: KindUser, Text: "prompt"},
		{Kind: KindAssistant, Text: "answer"},
	}
	if got := pane.Snapshot(); !reflect.DeepEqual(got, streaming) {
		t.Fatalf("Snapshot() while streaming = %+v, want %+v", got, streaming)
	}

	pane.Commit()
	if got := pane.Snapshot(); !reflect.DeepEqual(got, streaming) {
		t.Fatalf("Snapshot() after commit = %+v, want %+v", got, streaming)
	}
}
