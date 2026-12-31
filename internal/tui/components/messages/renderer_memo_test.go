package messages

import (
	"testing"

	"github.com/bluespada/ranch"
	"github.com/bluespada/ranch-ui-kit/components"
)

func TestShouldReportTheRememberedHeightWhenTheKeyMatches(t *testing.T) {
	renderer := &RowRenderer{}
	colors := testColors()
	item := Item{Kind: KindUser, Text: "hello"}

	renderer.RememberHeight(0, colors, item, 80, Options{}, false, 7)

	height, ok := renderer.Height(0, colors, item, 80, Options{}, false)
	if !ok || height != 7 {
		t.Fatalf("Height() = (%d, %v), want (7, true)", height, ok)
	}
}

func TestShouldMissTheHeightWhenTheItemChanges(t *testing.T) {
	renderer := &RowRenderer{}
	colors := testColors()
	renderer.RememberHeight(0, colors, Item{Kind: KindUser, Text: "a"}, 80, Options{}, false, 7)

	if _, ok := renderer.Height(0, colors, Item{Kind: KindUser, Text: "b"}, 80, Options{}, false); ok {
		t.Fatal("Height() hit after the item changed")
	}
}

func TestShouldMissTheHeightWhenTheWidthChanges(t *testing.T) {
	renderer := &RowRenderer{}
	colors := testColors()
	item := Item{Kind: KindUser, Text: "a"}
	renderer.RememberHeight(0, colors, item, 80, Options{}, false, 7)

	if _, ok := renderer.Height(0, colors, item, 40, Options{}, false); ok {
		t.Fatal("Height() hit after the width changed")
	}
}

func TestShouldMissTheHeightWhenTheOptionsChange(t *testing.T) {
	renderer := &RowRenderer{}
	colors := testColors()
	item := Item{Kind: KindReasoning, Text: "a"}
	renderer.RememberHeight(0, colors, item, 80, Options{ShowReasoning: true}, false, 7)

	if _, ok := renderer.Height(0, colors, item, 80, Options{ShowReasoning: false}, false); ok {
		t.Fatal("Height() hit after the options changed")
	}
}

func TestShouldMissTheHeightWhenTheTrailingFlagChanges(t *testing.T) {
	renderer := &RowRenderer{}
	colors := testColors()
	item := Item{Kind: KindUser, Text: "a"}
	renderer.RememberHeight(0, colors, item, 80, Options{}, false, 7)

	if _, ok := renderer.Height(0, colors, item, 80, Options{}, true); ok {
		t.Fatal("Height() hit after the trailing flag changed")
	}
}

func TestShouldMissTheHeightForAnUnrememberedIndex(t *testing.T) {
	renderer := &RowRenderer{}
	colors := testColors()
	if _, ok := renderer.Height(0, colors, Item{Kind: KindUser, Text: "a"}, 80, Options{}, false); ok {
		t.Fatal("Height() hit for an index never remembered")
	}
}

func TestShouldShiftTheHeightsAlongWithTheSlots(t *testing.T) {
	renderer := &RowRenderer{}
	colors := testColors()
	second := Item{Kind: KindNotice, Level: NoticeWarn, Text: "second"}
	renderer.RememberHeight(0, colors, Item{Kind: KindNotice, Level: NoticeInfo, Text: "first"}, 80, Options{}, false, 3)
	renderer.RememberHeight(1, colors, second, 80, Options{}, false, 9)

	renderer.Shift(1)

	height, ok := renderer.Height(0, colors, second, 80, Options{}, false)
	if !ok || height != 9 {
		t.Fatalf("Height(0) = (%d, %v), want (9, true)", height, ok)
	}
	if _, ok := renderer.Height(1, colors, second, 80, Options{}, false); ok {
		t.Fatal("Shift() kept a height past the shortened list")
	}
}

func TestShouldResetTheHeights(t *testing.T) {
	renderer := &RowRenderer{}
	colors := testColors()
	item := Item{Kind: KindUser, Text: "a"}
	renderer.RememberHeight(0, colors, item, 80, Options{}, false, 7)

	renderer.Reset()

	if _, ok := renderer.Height(0, colors, item, 80, Options{}, false); ok {
		t.Fatal("Reset() kept a remembered height")
	}
}

func TestShouldDropBuiltSlotsOutsideTheRetainedWindowAndKeepHeights(t *testing.T) {
	renderer := &RowRenderer{}
	colors := testColors()
	items := []Item{
		{Kind: KindNotice, Level: NoticeInfo, Text: "first"},
		{Kind: KindNotice, Level: NoticeWarn, Text: "second"},
		{Kind: KindNotice, Level: NoticeError, Text: "third"},
	}
	for i, item := range items {
		renderer.Render(i, &components.Markdown{}, item, colors, 80, Options{}, false)
		renderer.RememberHeight(i, colors, item, 80, Options{}, false, i+1)
	}

	renderer.Trim(3, 1)

	if got := renderer.Get(0); got != nil {
		t.Fatal("Trim() kept a slot below the retained window")
	}
	if got := renderer.Get(1); got != nil {
		t.Fatal("Trim() kept a slot below the retained window")
	}
	if got := renderer.Get(2); got == nil {
		t.Fatal("Trim() dropped a slot inside the retained window")
	}
	if height, ok := renderer.Height(0, colors, items[0], 80, Options{}, false); !ok || height != 1 {
		t.Fatalf("Trim() dropped a height for row 0: (%d, %v)", height, ok)
	}
}

func TestShouldDropSlotsAndHeightsPastTheRowCount(t *testing.T) {
	renderer := &RowRenderer{}
	colors := testColors()
	item := Item{Kind: KindNotice, Level: NoticeInfo, Text: "first"}
	renderer.Render(5, &components.Markdown{}, item, colors, 80, Options{}, false)
	renderer.RememberHeight(5, colors, item, 80, Options{}, false, 4)

	renderer.Trim(1, 256)

	if got := renderer.Get(5); got != nil {
		t.Fatal("Trim() kept a slot past the row count")
	}
	if _, ok := renderer.Height(5, colors, item, 80, Options{}, false); ok {
		t.Fatal("Trim() kept a height past the row count")
	}
}

func TestShouldReturnTheRetainedElementWhenLazyFindsAValidSlot(t *testing.T) {
	renderer := &RowRenderer{}
	colors := testColors()
	item := Item{Kind: KindNotice, Level: NoticeInfo, Text: "first"}
	built := renderer.Render(0, &components.Markdown{}, item, colors, 80, Options{}, false)

	got := renderer.Lazy(0, &components.Markdown{}, item, colors, 80, Options{}, false)

	if got != built {
		t.Fatal("Lazy() rebuilt a row whose retained slot was valid")
	}
}

func TestShouldReturnAMemoizedLazyRowWhenTheSlotIsGone(t *testing.T) {
	renderer := &RowRenderer{}
	colors := testColors()
	item := Item{Kind: KindNotice, Level: NoticeInfo, Text: "first"}
	renderer.RememberHeight(0, colors, item, 80, Options{}, false, 6)

	got := renderer.Lazy(0, &components.Markdown{}, item, colors, 80, Options{}, false)

	lazy, ok := got.(LazyRow)
	if !ok {
		t.Fatalf("Lazy() = %T, want LazyRow", got)
	}
	if lazy.Height != 6 {
		t.Fatalf("LazyRow.Height = %d, want 6", lazy.Height)
	}
}

func TestShouldBuildATransientRowWhenTheSlotIsGoneAndNoHeightIsMemoized(t *testing.T) {
	renderer := &RowRenderer{}
	colors := testColors()
	item := Item{Kind: KindNotice, Level: NoticeInfo, Text: "first"}

	got := renderer.Lazy(0, &components.Markdown{}, item, colors, 80, Options{}, false)

	if _, ok := got.(LazyRow); ok {
		t.Fatal("Lazy() returned a LazyRow with no memoized height")
	}
	if got == nil {
		t.Fatal("Lazy() returned nil for a non-empty row")
	}
	if _, ok := renderer.Height(0, colors, item, 80, Options{}, false); !ok {
		t.Fatal("Lazy() built transiently but did not remember the height")
	}
}

func TestShouldNotRetainTheLazyRowAfterLazyReturns(t *testing.T) {
	renderer := &RowRenderer{}
	colors := testColors()
	item := Item{Kind: KindNotice, Level: NoticeInfo, Text: "first"}
	renderer.RememberHeight(0, colors, item, 80, Options{}, false, 6)

	renderer.Lazy(0, &components.Markdown{}, item, colors, 80, Options{}, false)

	if got := renderer.Get(0); got != nil {
		t.Fatal("Lazy() retained a row element")
	}
}

func TestShouldClampTheLazyRowHeightToMaxHeight(t *testing.T) {
	lazy := LazyRow{Height: 10}

	got := lazy.Measure(ranch.Constraints{MaxWidth: 40, MaxHeight: 4})

	if got.Height != 4 {
		t.Fatalf("Measure() height = %d, want 4", got.Height)
	}
}

func TestShouldReportTheLazyRowHeightUnderNoMaxHeight(t *testing.T) {
	lazy := LazyRow{Height: 10}

	got := lazy.Measure(ranch.Constraints{MaxWidth: 40})

	if got != (ranch.Size{Width: 40, Height: 10}) {
		t.Fatalf("Measure() = %+v, want {40 10}", got)
	}
}

func TestShouldNotRetainTheBuiltElementWhenLazyPaintRuns(t *testing.T) {
	renderer := &RowRenderer{}
	colors := testColors()
	item := Item{Kind: KindNotice, Level: NoticeInfo, Text: "first"}
	renderer.RememberHeight(0, colors, item, 80, Options{}, false, 6)
	lazy := renderer.Lazy(0, &components.Markdown{}, item, colors, 80, Options{}, false).(LazyRow)

	built := lazy.Build()

	if built == nil {
		t.Fatal("LazyRow.Build() = nil, want the painted row")
	}
	if got := renderer.Get(0); got != nil {
		t.Fatal("LazyRow.Build() retained the row element")
	}
}
func TestShouldRenderAMarkdownRowWhenLazyReceivesNoDocument(t *testing.T) {
	renderer := &RowRenderer{}
	colors := testColors()
	item := Item{Kind: KindAssistant, Text: "**markdown** body"}

	got := renderer.Lazy(0, nil, item, colors, 80, Options{}, true)

	if got == nil {
		t.Fatal("Lazy() returned nil for a markdown row with no document")
	}
	if height, ok := renderer.Height(0, colors, item, 80, Options{}, true); !ok || height == 0 {
		t.Fatalf("Lazy() height = (%d, %v), want a positive memoized height", height, ok)
	}
	if _, ok := got.(LazyRow); ok {
		t.Fatal("LazyRow returned before a height was memoized")
	}
}
func TestShouldReportTheHeightAndSlotCounts(t *testing.T) {
	renderer := &RowRenderer{}
	colors := testColors()
	item := Item{Kind: KindNotice, Level: NoticeInfo, Text: "first"}
	renderer.Render(0, &components.Markdown{}, item, colors, 80, Options{}, false)
	renderer.RememberHeight(1, colors, item, 80, Options{}, false, 3)

	if got := renderer.Heights(); got != 2 {
		t.Fatalf("Heights() = %d, want 2", got)
	}
	total, built := renderer.Slots()
	if total != 1 || built != 1 {
		t.Fatalf("Slots() = (%d, %d), want (1, 1)", total, built)
	}
}

func TestShouldNotCountASlotWithoutABuiltElement(t *testing.T) {
	renderer := &RowRenderer{}
	colors := testColors()
	item := Item{Kind: KindNotice, Level: NoticeInfo, Text: "first"}
	renderer.Render(0, &components.Markdown{}, item, colors, 80, Options{}, false)
	renderer.Trim(1, 0)

	total, built := renderer.Slots()
	if total != 1 || built != 0 {
		t.Fatalf("Slots() = (%d, %d), want (1, 0)", total, built)
	}
}

func TestShouldRebuildTheRowWhenItsMarkdownSnapshotChanges(t *testing.T) {
	renderer := &RowRenderer{}
	colors := testColors()
	doc := &components.Markdown{}
	item := Item{Kind: KindAssistant, Text: "first"}

	first := renderer.Render(0, doc, item, colors, 80, Options{}, true)
	second := renderer.Render(0, doc, Item{Kind: KindAssistant, Text: "second"}, colors, 80, Options{}, true)

	if first == second {
		t.Fatal("Render() kept the row after its markdown content changed")
	}
}

func TestShouldNotUseMarkdownForAUserRow(t *testing.T) {
	if UsesMarkdown(Item{Kind: KindUser, Text: "x"}, Options{}) {
		t.Fatal("UsesMarkdown(user) = true, want false: user rows render as plain text")
	}
}

func TestShouldUseMarkdownForAnAssistantRow(t *testing.T) {
	if !UsesMarkdown(Item{Kind: KindAssistant, Text: "x"}, Options{}) {
		t.Fatal("UsesMarkdown(assistant) = false, want true")
	}
}

func TestShouldNotUseMarkdownForAHiddenReasoningRow(t *testing.T) {
	if UsesMarkdown(Item{Kind: KindReasoning, Text: "x"}, Options{}) {
		t.Fatal("UsesMarkdown(hidden reasoning) = true, want false")
	}
}

func TestShouldUseMarkdownForAShownReasoningRow(t *testing.T) {
	if !UsesMarkdown(Item{Kind: KindReasoning, Text: "x"}, Options{ShowReasoning: true}) {
		t.Fatal("UsesMarkdown(shown reasoning) = false, want true")
	}
}

func TestShouldNotUseMarkdownForACollapsedCompactionRow(t *testing.T) {
	if UsesMarkdown(Item{Kind: KindCompaction, Text: "x"}, Options{}) {
		t.Fatal("UsesMarkdown(collapsed compaction) = true, want false")
	}
}

func TestShouldUseMarkdownForAnExpandedCompactionRow(t *testing.T) {
	if !UsesMarkdown(Item{Kind: KindCompaction, Text: "x"}, Options{Expanded: true}) {
		t.Fatal("UsesMarkdown(expanded compaction) = false, want true")
	}
}

func TestShouldNotUseMarkdownForAToolRow(t *testing.T) {
	if UsesMarkdown(Item{Kind: KindTool, Text: "x"}, Options{}) {
		t.Fatal("UsesMarkdown(tool) = true, want false")
	}
}

func TestShouldNotUseMarkdownForANoticeRow(t *testing.T) {
	if UsesMarkdown(Item{Kind: KindNotice, Text: "x"}, Options{}) {
		t.Fatal("UsesMarkdown(notice) = true, want false")
	}
}

func TestShouldAllowMarkdownForAMarkdownKind(t *testing.T) {
	if !CanUseMarkdown(Item{Kind: KindAssistant}) {
		t.Fatal("CanUseMarkdown(assistant) = false, want true")
	}
}

func TestShouldNotAllowMarkdownForAToolKind(t *testing.T) {
	if CanUseMarkdown(Item{Kind: KindTool}) {
		t.Fatal("CanUseMarkdown(tool) = true, want false")
	}
}

func TestShouldPaintTheLazyRowThroughItsBuild(t *testing.T) {
	lazy := LazyRow{Height: 1}
	lazy.Paint(&ranch.Painter{})
}
func TestShouldNotReturnAStaleElementWhenTheSlotKeyDiffers(t *testing.T) {
	renderer := &RowRenderer{}
	colors := testColors()
	item := Item{Kind: KindNotice, Level: NoticeInfo, Text: "first"}
	built := renderer.Render(0, &components.Markdown{}, item, colors, 80, Options{}, false)

	got := renderer.Lazy(0, &components.Markdown{}, Item{Kind: KindNotice, Level: NoticeWarn, Text: "first"}, colors, 80, Options{}, false)

	if got == built {
		t.Fatal("Lazy() returned the stale retained element after the item changed")
	}
}
