package reasoning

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
		Accent:     ranch.ColorHex("7AA2F7"),
	}
}

func TestShouldReturnNilWhenTextIsEmpty(t *testing.T) {
	if got := Render(&components.Markdown{}, Input{}, testColors(), 80, 0, false, true); got != nil {
		t.Fatalf("Render(empty) = %#v, want nil", got)
	}
}

func TestShouldRenderThoughtSummaryWithDurationWhenCollapsed(t *testing.T) {
	el := Render(&components.Markdown{}, Input{Text: "thinking", DurationMs: 1200}, testColors(), 80, 0, false, false)
	h := rentest.Render(t, testHost{el: el}, rentest.Size{Width: 60, Height: 2})
	defer h.Close()

	if !h.WaitText(" Thought for 2s") {
		t.Fatalf("screen = %q, want the collapsed summary with the rounded duration", h.Text())
	}
}

func TestShouldAlignThoughtWithTheAssistantBullet(t *testing.T) {
	colors := testColors()
	thought := Render(&components.Markdown{}, Input{Text: "thinking", DurationMs: 1000}, colors, 60, 0, false, false)
	bullet := components.MessageContent{
		PrefixStyle: components.PrefixShimmerWave,
		Prefix:      components.Gutter{Glyph: "•", Color: colors.Foreground},
		Content:     ranch.Text{Child: "Hi"},
		Style:       colors.StreamStyle(),
		Finished:    true,
	}
	h := rentest.Render(t, testHost{el: ranch.Column(thought, bullet)}, rentest.Size{Width: 20, Height: 2})
	defer h.Close()

	if h.Cell(2, 0) != "T" || h.Cell(2, 1) != "H" {
		t.Fatalf("cell(2,0)=%q cell(2,1)=%q, want both rows aligned at column 2", h.Cell(2, 0), h.Cell(2, 1))
	}
	if h.Cell(0, 0) != " " || h.Cell(1, 0) != " " || h.Cell(0, 1) != "•" || h.Cell(1, 1) != " " {
		t.Fatalf("screen = %q, want a one-cell blank gutter before Thought and a bullet before Hi", h.Text())
	}
}

func TestShouldRenderThoughtAloneWhenDurationIsUnset(t *testing.T) {
	el := Render(&components.Markdown{}, Input{Text: "thinking"}, testColors(), 80, 0, false, false)
	h := rentest.Render(t, testHost{el: el}, rentest.Size{Width: 60, Height: 2})
	defer h.Close()

	if !h.WaitText("Thought") || h.WaitText(" for ") {
		t.Fatalf("screen = %q, want Thought without a duration", h.Text())
	}
}

func TestShouldRenderTheThoughtMarkdownWhenExpanded(t *testing.T) {
	el := Render(&components.Markdown{}, Input{Text: "the plan"}, testColors(), 80, 0, false, true)
	h := rentest.Render(t, testHost{el: el}, rentest.Size{Width: 60, Height: 3})
	defer h.Close()

	if !h.WaitText("the plan") {
		t.Fatalf("screen = %q, want the expanded reasoning text", h.Text())
	}
}

func TestShouldRoundThoughtDurationUpToSeconds(t *testing.T) {
	cases := map[int64]string{
		200:   "1s",
		1200:  "2s",
		65000: "1m05s",
	}
	for in, want := range cases {
		if got := FormatDuration(in); got != want {
			t.Fatalf("FormatDuration(%d) = %q, want %q", in, got, want)
		}
	}
}
