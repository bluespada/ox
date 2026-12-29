package messages

import (
	"testing"

	"github.com/bluespada/ranch"
	"github.com/bluespada/ranch-ui-kit/components"

	uikit "github.com/bluespada/ranch-ui-kit"
)

func testColors() *uikit.Colors {
	return &uikit.Colors{
		Foreground: ranch.ColorHex("FFFFFF"),
		Muted:      ranch.ColorHex("808080"),
		Accent:     ranch.ColorHex("7AA2F7"),
		Danger:     ranch.ColorHex("FF0000"),
		Success:    ranch.ColorHex("00FF00"),
	}
}

func TestShouldReuseAUnchangedRowAcrossRenders(t *testing.T) {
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
	if h1 <= 0 || h1 != h2 {
		t.Fatalf("MeasureHeight(80) = %d then %d, want the same positive height", h1, h2)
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
