package messages

import (
	"testing"

	"github.com/bluespada/ranch"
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

	got := highlightSigils(el, plain, accent)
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
	line := highlightSigils(el, plain, accent).(ranch.Box).Children[0].(ranch.Spans).Lines[0]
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
	got := highlightSigils(el, ranch.ColorHex("e5e5e5"), ranch.ColorHex("7aa2f7"))
	if got.(ranch.Box).Children[0].(ranch.Spans).Lines[0][0].Style.Bold {
		t.Fatalf("got = %+v, want an unchanged markdown element", got)
	}
}
