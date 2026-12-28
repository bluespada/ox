package messages

import (
	"testing"

	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"
	"github.com/bluespada/ranch-ui-kit/components"
)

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
