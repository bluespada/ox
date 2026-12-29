package messages

import (
	"testing"

	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"
	"github.com/bluespada/ranch-ui-kit/components"
)

func compactionTestColors() *uikit.Colors {
	return &uikit.Colors{
		Foreground: ranch.ColorHex("FFFFFF"),
		Muted:      ranch.ColorHex("808080"),
		Dim:        ranch.ColorHex("606060"),
		Warning:    ranch.ColorHex("FFAA00"),
		Accent:     ranch.ColorHex("7AA2F7"),
	}
}

func TestShouldRenderACollapsedCompactionRowWithTokenCountAndHint(t *testing.T) {
	colors := compactionTestColors()
	doc := &components.Markdown{}
	row, ok := renderCompaction(doc, Item{Kind: KindCompaction, TokensBefore: 12345, TokensAfter: 3200, Text: "## Goal\nkeep"}, colors, 80, false).(*messageRow)
	if !ok {
		t.Fatal("renderCompaction() = not a messageRow")
	}
	spans, ok := row.content.(ranch.Spans)
	if !ok {
		t.Fatalf("compaction content = %#v, want spans", row.content)
	}
	line := spans.Lines[0]
	if len(line) != 5 {
		t.Fatalf("collapsed compaction spans = %d, want 5 (label, before, arrow, after, unit+hint)", len(line))
	}
	if line[0].Text != "Compacted from " || line[1].Text != "12,345" || line[2].Text != " -> " || line[3].Text != "3,200" || line[4].Text != " tokens (ctrl+o to expand)" {
		t.Fatalf("collapsed spans = %+v, want label, before, arrow, after, and expand hint", line)
	}
	if line[1].Style.Color != colors.Warning || line[3].Style.Color != colors.Warning {
		t.Fatalf("token count colors = %v, %v, want warning", line[1].Style.Color, line[3].Style.Color)
	}
}

func TestShouldRenderAnExpandedCompactionRowWithTheSummaryMarkdown(t *testing.T) {
	colors := compactionTestColors()
	doc := &components.Markdown{}
	row, ok := renderCompaction(doc, Item{Kind: KindCompaction, TokensBefore: 12345, Text: "## Goal\nkeep"}, colors, 80, true).(*messageRow)
	if !ok {
		t.Fatal("renderCompaction(expanded) = not a messageRow")
	}
	box, ok := row.content.(ranch.Box)
	if !ok {
		t.Fatalf("expanded compaction content = %#v, want a box", row.content)
	}
	if len(box.Children) != 2 {
		t.Fatalf("expanded compaction children = %d, want header and summary", len(box.Children))
	}
}

func TestShouldRenderTheHeaderWithoutASummaryWhenCompactionTextIsEmpty(t *testing.T) {
	colors := compactionTestColors()
	if got := renderCompaction(&components.Markdown{}, Item{Kind: KindCompaction, TokensBefore: 10}, colors, 80, true); got == nil {
		t.Fatal("expanded compaction without summary = nil, want the collapsed header row")
	}
}
