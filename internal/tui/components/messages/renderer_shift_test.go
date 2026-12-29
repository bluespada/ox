package messages

import (
	"testing"

	"github.com/bluespada/ranch-ui-kit/components"
)

func TestShouldKeepTheSurvivingRowElementWhenShifted(t *testing.T) {
	renderer := &RowRenderer{}
	colors := testColors()
	docs := []*components.Markdown{{}, {}, {}}
	items := []Item{
		{Kind: KindNotice, Level: NoticeInfo, Text: "first"},
		{Kind: KindNotice, Level: NoticeWarn, Text: "second"},
		{Kind: KindNotice, Level: NoticeError, Text: "third"},
	}
	for i, item := range items {
		renderer.Render(i, docs[i], item, colors, 80, Options{}, false)
	}
	second := renderer.Get(1)

	renderer.Shift(1)

	if got := renderer.Get(0); got != second {
		t.Fatal("Shift() dropped the surviving row's cached element")
	}
	if got := renderer.Get(2); got != nil {
		t.Fatal("Shift() kept a row element past the shortened list")
	}
}

func TestShouldKeepTheRowElementWhenShiftedByZero(t *testing.T) {
	renderer := &RowRenderer{}
	colors := testColors()
	doc := &components.Markdown{}
	renderer.Render(0, doc, Item{Kind: KindNotice, Text: "only"}, colors, 80, Options{}, true)
	only := renderer.Get(0)

	renderer.Shift(0)

	if got := renderer.Get(0); got != only {
		t.Fatal("Shift(0) dropped the cached row")
	}
}

func TestShouldDropEveryRowElementWhenShiftCoversTheWholeList(t *testing.T) {
	renderer := &RowRenderer{}
	colors := testColors()
	doc := &components.Markdown{}
	renderer.Render(0, doc, Item{Kind: KindNotice, Text: "only"}, colors, 80, Options{}, true)

	renderer.Shift(5)

	if got := renderer.Get(0); got != nil {
		t.Fatal("Shift(past the end) kept a cached row")
	}
}
