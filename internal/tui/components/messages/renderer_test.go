package messages

import (
	"testing"

	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"
	"github.com/bluespada/ranch-ui-kit/components"
	"github.com/bluespada/ranch/pkg/rentest"
)

func testColors() *uikit.Colors {
	return &uikit.Colors{
		Foreground: ranch.ColorHex("FFFFFF"),
		Background: ranch.ColorHex("000000"),
		Muted:      ranch.ColorHex("808080"),
		Accent:     ranch.ColorHex("7AA2F7"),
		Danger:     ranch.ColorHex("FF0000"),
		Success:    ranch.ColorHex("00FF00"),
	}
}

func TestShouldReuseAnUnchangedRowAcrossRenders(t *testing.T) {
	renderer := &RowRenderer{}
	colors := testColors()
	doc := &components.Markdown{}
	item := Item{Kind: KindTool, Name: "shell", Args: "echo hi"}

	first := renderer.Render(0, doc, item, colors, 80, Options{}, true)
	second := renderer.Render(0, doc, item, colors, 80, Options{}, true)

	if first != second {
		t.Fatal("Render() rebuilt an unchanged row")
	}
}

func TestShouldRebuildANoticeRowWhenItsLevelChanges(t *testing.T) {
	renderer := &RowRenderer{}
	colors := testColors()
	doc := &components.Markdown{}

	first := renderer.Render(0, doc, Item{Kind: KindNotice, Level: NoticeInfo, Text: "hi"}, colors, 80, Options{}, true)
	second := renderer.Render(0, doc, Item{Kind: KindNotice, Level: NoticeWarn, Text: "hi"}, colors, 80, Options{}, true)

	if first == second {
		t.Fatal("Render() kept the notice row after its level changed")
	}
}

func TestShouldRebuildARowWhenTheItemChanges(t *testing.T) {
	renderer := &RowRenderer{}
	colors := testColors()
	doc := &components.Markdown{}

	first := renderer.Render(0, doc, Item{Kind: KindTool, Name: "shell", Args: "a"}, colors, 80, Options{}, true)
	second := renderer.Render(0, doc, Item{Kind: KindTool, Name: "shell", Args: "a", Failed: true}, colors, 80, Options{}, true)

	if first == second {
		t.Fatal("Render() kept the row after its failed flag changed")
	}
}

func TestShouldRebuildARowWhenItsWidthChanges(t *testing.T) {
	renderer := &RowRenderer{}
	colors := testColors()
	doc := &components.Markdown{}
	item := Item{Kind: KindUser, Text: "hello"}

	first := renderer.Render(0, doc, item, colors, 80, Options{}, true)
	second := renderer.Render(0, doc, item, colors, 40, Options{}, true)

	if first == second {
		t.Fatal("Render() kept the row after the width changed")
	}
}

func TestShouldMeasureACachedRowOncePerWidth(t *testing.T) {
	renderer := &RowRenderer{}
	colors := testColors()
	doc := &components.Markdown{}
	item := Item{Kind: KindUser, Text: "hello"}
	renderer.Render(0, doc, item, colors, 80, Options{}, true)

	row := renderer.Get(0)
	h1 := row.MeasureHeight(80)
	h2 := row.MeasureHeight(80)
	if h1 != h2 {
		t.Fatalf("MeasureHeight(80) = %d then %d, want the same height", h1, h2)
	}
}

func TestShouldReturnNoRowForAnOutOfRangeIndex(t *testing.T) {
	renderer := &RowRenderer{}
	if got := renderer.Get(3); got != nil {
		t.Fatalf("Get(3) = %v, want nil", got)
	}
}

func TestShouldKeepThePaddedRowHeightWhenNotLast(t *testing.T) {
	renderer := &RowRenderer{}
	colors := testColors()
	doc := &components.Markdown{}
	item := Item{Kind: KindTool, Name: "shell", Args: "a"}

	renderer.Render(0, doc, item, colors, 80, Options{}, false)
	padded := renderer.Get(0).MeasureHeight(80)
	renderer.Render(1, doc, item, colors, 80, Options{}, true)
	plain := renderer.Get(1).MeasureHeight(80)

	if padded != plain+1 {
		t.Fatalf("padded row height = %d, plain row height = %d, want one extra line for the pad", padded, plain)
	}
}

type rowHost struct {
	el ranch.Element
}

func (h rowHost) Render() ranch.Element { return h.el }

func TestShouldReturnNilForEmptyItems(t *testing.T) {
	colors := testColors()
	doc := &components.Markdown{}
	cases := []Item{
		{Kind: KindUser},
		{Kind: KindAssistant},
		{Kind: KindReasoning},
		{Kind: KindNotice},
	}
	for _, item := range cases {
		if got := Render(doc, item, colors, 80, Options{}); got != nil {
			t.Fatalf("Render(%+v) = %#v, want nil for an empty row", item, got)
		}
	}
}

func TestShouldRenderACompactionHeaderEvenWithoutASummary(t *testing.T) {
	el := Render(&components.Markdown{}, Item{Kind: KindCompaction, TokensBefore: 10}, testColors(), 80, Options{Expanded: true})
	if el == nil {
		t.Fatal("Render(compaction without summary) = nil, want the header row")
	}
}

func TestShouldDispatchEachKindToItsRow(t *testing.T) {
	colors := testColors()
	doc := &components.Markdown{}
	el := Render(doc, Item{Kind: KindTool, Name: "shell", Args: "ls"}, colors, 80, Options{})
	h := rentest.Render(t, rowHost{el: el}, rentest.Size{Width: 60, Height: 2})
	defer h.Close()

	if !h.WaitText("Ran Shell") {
		t.Fatalf("screen = %q, want the tool row", h.Text())
	}
}

func TestShouldRenderAnUnknownKindAsNil(t *testing.T) {
	if got := Render(&components.Markdown{}, Item{Kind: Kind(99)}, testColors(), 80, Options{}); got != nil {
		t.Fatalf("Render(unknown kind) = %#v, want nil", got)
	}
}
