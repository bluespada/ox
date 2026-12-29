package compaction

import (
	"testing"

	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"
	"github.com/bluespada/ranch-ui-kit/components"
	"github.com/bluespada/ranch/pkg/rentest"
)

type testHost struct {
	el ranch.Element
}

func (h testHost) Render() ranch.Element { return h.el }

func testColors() *uikit.Colors {
	return &uikit.Colors{
		Foreground: ranch.ColorHex("FFFFFF"),
		Background: ranch.ColorHex("000000"),
		Muted:      ranch.ColorHex("808080"),
		Dim:        ranch.ColorHex("606060"),
		Warning:    ranch.ColorHex("FFAA00"),
		Accent:     ranch.ColorHex("7AA2F7"),
	}
}

func TestShouldRenderCollapsedHeaderWithTokenCountAndExpandHint(t *testing.T) {
	el := Render(&components.Markdown{}, Input{TokensBefore: 12345, TokensAfter: 3200, Text: "## Goal"}, testColors(), 80, false)
	h := rentest.Render(t, testHost{el: el}, rentest.Size{Width: 80, Height: 3})
	defer h.Close()

	if !h.WaitText("Compacted from 12,345 -> 3,200 tokens (ctrl+o to expand)") {
		t.Fatalf("screen = %q, want the collapsed header with comma-grouped counts", h.Text())
	}
}

func TestShouldRenderCollapsedHeaderWithCollapseHintWhenExpanded(t *testing.T) {
	el := Render(&components.Markdown{}, Input{TokensBefore: 10, TokensAfter: 5}, testColors(), 80, true)
	h := rentest.Render(t, testHost{el: el}, rentest.Size{Width: 80, Height: 3})
	defer h.Close()

	if !h.WaitText("Compacted from 10 -> 5 tokens (ctrl+o to collapse)") {
		t.Fatalf("screen = %q, want the collapse hint on the header", h.Text())
	}
}

func TestShouldRenderTheSummaryMarkdownUnderTheHeaderWhenExpanded(t *testing.T) {
	el := Render(&components.Markdown{}, Input{TokensBefore: 10, TokensAfter: 5, Text: "Goal keep"}, testColors(), 80, true)
	h := rentest.Render(t, testHost{el: el}, rentest.Size{Width: 80, Height: 5})
	defer h.Close()

	if !h.WaitText("Compacted from 10") || !h.WaitText("Goal keep") {
		t.Fatalf("screen = %q, want the header and the summary under it", h.Text())
	}
}

func TestShouldOmitTheSummaryWhenCollapsed(t *testing.T) {
	el := Render(&components.Markdown{}, Input{TokensBefore: 10, TokensAfter: 5, Text: "Goal keep"}, testColors(), 80, false)
	h := rentest.Render(t, testHost{el: el}, rentest.Size{Width: 80, Height: 5})
	defer h.Close()

	if !h.WaitText("Compacted from 10") {
		t.Fatalf("screen = %q, want the collapsed header", h.Text())
	}
	if h.WaitText("Goal keep") {
		t.Fatalf("screen = %q, want no summary while collapsed", h.Text())
	}
}

func TestShouldPaintBothTokenCountsInTheWarningColor(t *testing.T) {
	colors := testColors()
	spans := headerLine(12345, 3200, colors, false)
	line := spans.Lines[0]
	if line[0].Style.Color != colors.Muted {
		t.Fatalf("label style = %+v, want muted", line[0].Style)
	}
	if line[1].Style.Color != colors.Warning || !line[1].Style.Bold {
		t.Fatalf("count style = %+v, want bold warning", line[1].Style)
	}
	if line[3].Style.Color != colors.Warning || !line[3].Style.Bold {
		t.Fatalf("second count style = %+v, want bold warning", line[3].Style)
	}
}

func TestShouldFormatTokenCountsWithCommas(t *testing.T) {
	spans := headerLine(5, 1234567, testColors(), false)
	line := spans.Lines[0]
	if line[1].Text != "5" || line[3].Text != "1,234,567" {
		t.Fatalf("counts = %q and %q, want 5 and 1,234,567", line[1].Text, line[3].Text)
	}
}
