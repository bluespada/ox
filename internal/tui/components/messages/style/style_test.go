package style

import (
	"testing"

	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"
)

func TestShouldHighlightSigilsOnlyInPlainMarkdownRuns(t *testing.T) {
	plain := ranch.ColorHex("e5e5e5")
	code := ranch.ColorHex("123456")
	accent := ranch.ColorHex("7aa2f7")
	el := ranch.Box{Children: []ranch.Element{
		ranch.Spans{Lines: [][]ranch.Span{{
			{Text: "use ", Style: ranch.TextStyle{Color: plain}},
			{Text: "$teach-me", Style: ranch.TextStyle{Color: plain}},
			{Text: " and ", Style: ranch.TextStyle{Color: plain}},
			{Text: "$HOME", Style: ranch.TextStyle{Color: code}},
		}}},
	}}

	got := HighlightSigils(el, plain, accent)
	line := got.(ranch.Box).Children[0].(ranch.Spans).Lines[0]
	if len(line) != 4 || line[0].Text != "use " || line[1].Text != "$teach-me" || line[2].Text != " and " || line[3].Text != "$HOME" {
		t.Fatalf("line = %+v, want plain runs split around the skill token", line)
	}
	if !line[1].Style.Bold || line[1].Style.Color != accent {
		t.Fatalf("skill token style = %+v, want bold accent", line[1].Style)
	}
	if line[3].Style.Bold || line[3].Style.Color != code {
		t.Fatalf("code token style = %+v, want the code color untouched", line[3].Style)
	}
}

func TestShouldHighlightMentionsInPlainMarkdownRuns(t *testing.T) {
	plain := ranch.ColorHex("e5e5e5")
	accent := ranch.ColorHex("7aa2f7")
	el := ranch.Box{Children: []ranch.Element{
		ranch.Spans{Lines: [][]ranch.Span{{{Text: "see @cmd/ox/main.go now", Style: ranch.TextStyle{Color: plain}}}}},
	}}
	line := HighlightSigils(el, plain, accent).(ranch.Box).Children[0].(ranch.Spans).Lines[0]
	if len(line) != 3 || line[0].Text != "see " || line[1].Text != "@cmd/ox/main.go" || line[2].Text != " now" {
		t.Fatalf("line = %+v, want the mention token split out", line)
	}
	if !line[1].Style.Bold || line[1].Style.Color != accent {
		t.Fatalf("mention token style = %+v, want bold accent", line[1].Style)
	}
}

func TestShouldLeaveMarkdownWithoutSigilsUntouched(t *testing.T) {
	el := ranch.Box{Children: []ranch.Element{
		ranch.Spans{Lines: [][]ranch.Span{{{Text: "plain text"}}}},
	}}
	got := HighlightSigils(el, ranch.ColorHex("e5e5e5"), ranch.ColorHex("7aa2f7"))
	if got.(ranch.Box).Children[0].(ranch.Spans).Lines[0][0].Style.Bold {
		t.Fatalf("got = %+v, want an unchanged markdown element", got)
	}
}

func TestShouldPaintEveryReasoningMarkdownColorMuted(t *testing.T) {
	muted := ranch.ColorHex("808080")
	pal := MutedMarkdownStyle(&uikit.Colors{Muted: muted}).Palette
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

func TestShouldGroupThousands(t *testing.T) {
	cases := map[int64]string{
		0:       "0",
		999:     "999",
		1000:    "1,000",
		12345:   "12,345",
		1234567: "1,234,567",
	}
	for in, want := range cases {
		if got := GroupThousands(in); got != want {
			t.Fatalf("GroupThousands(%d) = %q, want %q", in, got, want)
		}
	}
}
