package threads

import (
	"strings"
	"testing"

	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"
	"github.com/bluespada/ranch/pkg/rentest"
)

func TestShouldRenderUserMessageAssistantMarkdownAndToolRows(t *testing.T) {
	pane := New(
		Item{Kind: KindUser, Text: "hi"},
		Item{Kind: KindAssistant, Text: "## response"},
		Item{Kind: KindTool, Name: "read", Text: "main.go"},
	)
	h := rentest.Render(t, pane, rentest.Size{Width: 80, Height: 24})
	defer h.Close()

	if !h.WaitText("hi") || !h.WaitText("read main.go") || !h.WaitText("response") {
		t.Fatalf("screen = %q, want user, tool, and assistant rows", h.Text())
	}
}

func TestShouldRenderUserMessageAsMarkdownKeepingThePromptMarker(t *testing.T) {
	pane := New(Item{Kind: KindUser, Text: "**bold** `code`"})
	h := rentest.Render(t, pane, rentest.Size{Width: 80, Height: 24})
	defer h.Close()

	if !h.WaitText("bold") || !h.WaitText("code") {
		t.Fatalf("screen = %q, want user markdown text", h.Text())
	}
	if strings.Contains(h.Text(), "**bold**") || strings.Contains(h.Text(), "`code`") {
		t.Fatalf("screen = %q, want the markdown markers rendered away", h.Text())
	}
	if !strings.Contains(h.Text(), "> bold code") {
		t.Fatalf("screen = %q, want the literal prompt marker before the message", h.Text())
	}
}

func TestShouldRenderReasoningMarkdownRow(t *testing.T) {
	pane := New(Item{Kind: KindReasoning, Text: "**thinking** here"})
	h := rentest.Render(t, pane, rentest.Size{Width: 80, Height: 24})
	defer h.Close()

	if !h.WaitText("thinking") || !h.WaitText("here") {
		t.Fatalf("screen = %q, want reasoning markdown text", h.Text())
	}
}

func TestShouldPaintEveryReasoningMarkdownColorMuted(t *testing.T) {
	muted := ranch.ColorHex("808080")
	pal := mutedMarkdownStyle(uikit.Colors{Muted: muted}).Palette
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
