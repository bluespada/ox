package threads

import (
	"reflect"
	"strings"
	"testing"

	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"
	"github.com/bluespada/ranch-ui-kit/components"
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

	if !h.WaitText("hi") || !h.WaitText("Ran Read") || !h.WaitText("response") {
		t.Fatalf("screen = %q, want user, tool, and assistant rows", h.Text())
	}
}

func TestShouldRenderTheToolRowAsRanCallsWithExpandHint(t *testing.T) {
	pane := New(Item{Kind: KindTool, Name: "codemode", Args: `{"code":"await read('a'); await shell('ls'); // edit('x')\nawait read('b');"}`})
	h := rentest.Render(t, pane, rentest.Size{Width: 80, Height: 10})
	defer h.Close()

	if !h.WaitText("Ran Read, Shell (ctrl+o to expand)") {
		t.Fatalf("screen = %q, want the functions the codemode call invokes", h.Text())
	}
}

func TestShouldListUniqueCodemodeFunctionsFromCode(t *testing.T) {
	code := `const s = "read('x')"; await edit_patch({}); await read('a'); await read('b'); x.write('c')`
	got := codemodeCalls(code)
	want := []string{"edit_patch", "read"}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("codemodeCalls = %v, want %v", got, want)
	}
}

func TestShouldDisplayCodemodeFunctionNamesInCamelCase(t *testing.T) {
	cases := map[string]string{
		"shell":        "Shell",
		"edit_patch":   "EditPatch",
		"tools_search": "ToolsSearch",
		"skills_read":  "SkillsRead",
	}
	for in, want := range cases {
		if got := displayCall(in); got != want {
			t.Fatalf("displayCall(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestShouldMarkAFailedToolRow(t *testing.T) {
	pane := New(Item{Kind: KindTool, Name: "shell", Args: "false", Failed: true})
	h := rentest.Render(t, pane, rentest.Size{Width: 80, Height: 10})
	defer h.Close()

	if !h.WaitText("Ran Shell failed") {
		t.Fatalf("screen = %q, want the failed suffix on an errored tool row", h.Text())
	}
}

func TestShouldPulseTheToolGlyphWhileRunningAndColorItByResult(t *testing.T) {
	colors := uikit.Colors{
		Foreground: ranch.ColorHex("FFFFFF"),
		Danger:     ranch.ColorHex("FF0000"),
		Success:    ranch.ColorHex("00FF00"),
	}
	running, ok := renderTool(Item{Kind: KindTool, Name: "shell", Running: true}, &colors, false).(components.MessageContent)
	if !ok {
		t.Fatal("renderTool = not a MessageContent")
	}
	if running.Finished || running.PrefixStyle != components.PrefixPulsating {
		t.Fatalf("running tool = %+v, want a pulsing prefix", running)
	}
	failed, ok := renderTool(Item{Kind: KindTool, Name: "shell", Failed: true}, &colors, false).(components.MessageContent)
	if !ok {
		t.Fatal("renderTool = not a MessageContent")
	}
	if gutter, ok := failed.Prefix.(components.Gutter); !ok || gutter.Color != colors.Danger {
		t.Fatalf("failed tool prefix = %+v, want a Danger gutter", failed.Prefix)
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

	if !h.WaitText("Ran Shell") {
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

func TestShouldRoundThoughtDurationUpToSeconds(t *testing.T) {
	if got := formatThoughtDuration(200); got != "1s" {
		t.Fatalf("formatThoughtDuration(200) = %q, want 1s", got)
	}
	if got := formatThoughtDuration(65000); got != "1m05s" {
		t.Fatalf("formatThoughtDuration(65000) = %q, want 1m05s", got)
	}
}

func TestShouldPaintEveryReasoningMarkdownColorMuted(t *testing.T) {
	muted := ranch.ColorHex("808080")
	pal := mutedMarkdownStyle(&uikit.Colors{Muted: muted}).Palette
	for i, heading := range pal.Headings {
		if heading != muted {
			t.Fatalf("heading %d = %v, want muted", i, heading)
		}
	}
	colors := map[string]ranch.Color{
		"link": pal.Link, "link url": pal.LinkURL, "link title": pal.LinkTitle,
		"code": pal.Code, "code block": pal.CodeBlock, "quote": pal.Quote,
		"quote border": pal.QuoteBorder, "rule": pal.Rule, "list bullet": pal.ListBullet,
		"task checked": pal.TaskChecked, "task unchecked": pal.TaskUnchecked,
		"list enumeration": pal.ListEnumeration, "emph": pal.Emph, "strong": pal.Strong,
		"image": pal.Image, "image text": pal.ImageText, "text": pal.Text,
		"muted": pal.Muted, "dim": pal.Dim,
		"syntax comment": pal.Syntax.Comment, "syntax keyword": pal.Syntax.Keyword,
		"syntax function": pal.Syntax.Function, "syntax variable": pal.Syntax.Variable,
		"syntax string": pal.Syntax.String, "syntax number": pal.Syntax.Number,
		"syntax type": pal.Syntax.Type, "syntax operator": pal.Syntax.Operator,
		"syntax punctuation": pal.Syntax.Punctuation,
	}
	for name, color := range colors {
		if color != muted {
			t.Fatalf("%s = %v, want muted", name, color)
		}
	}
	if pal.CodeBG != ranch.ColorDefault || pal.CodeBlockBorder != ranch.ColorDefault {
		t.Fatalf("code block background/border = %v/%v, want unset", pal.CodeBG, pal.CodeBlockBorder)
	}
}

func TestShouldKeepDeltasOutOfTheFrozenTranscriptUntilCommit(t *testing.T) {
	pane := New(Item{Kind: KindUser, Text: "stored"})
	pane.StartTurn("prompt")
	pane.AppendText("answer")

	before := pane.store.Get()
	if want := []Item{{Kind: KindUser, Text: "stored"}}; !reflect.DeepEqual(before.Frozen, want) {
		t.Fatalf("frozen after delta = %+v, want %+v", before.Frozen, want)
	}
	if want := []Item{{Kind: KindUser, Text: "prompt"}, {Kind: KindAssistant, Text: "answer"}}; !reflect.DeepEqual(before.Delta, want) {
		t.Fatalf("delta after stream = %+v, want %+v", before.Delta, want)
	}

	pane.Commit()
	after := pane.store.Get()
	want := []Item{
		{Kind: KindUser, Text: "stored"},
		{Kind: KindUser, Text: "prompt"},
		{Kind: KindAssistant, Text: "answer"},
	}
	if !reflect.DeepEqual(after.Frozen, want) {
		t.Fatalf("frozen after commit = %+v, want %+v", after.Frozen, want)
	}
	if len(after.Delta) != 0 {
		t.Fatalf("delta after commit = %+v, want empty", after.Delta)
	}
}
