package messages

import (
	"testing"

	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"
)

func noticeTestColors() *uikit.Colors {
	return &uikit.Colors{
		Foreground: ranch.ColorHex("FFFFFF"),
		Muted:      ranch.ColorHex("808080"),
		Dim:        ranch.ColorHex("606060"),
		Warning:    ranch.ColorHex("FFAA00"),
		Danger:     ranch.ColorHex("FF0000"),
	}
}

func noticeRowFor(level NoticeKind) *messageRow {
	colors := noticeTestColors()
	row, ok := renderNotice(Item{Kind: KindNotice, Level: level, Text: "boom"}, colors).(*messageRow)
	if !ok {
		return nil
	}
	return row
}

func spansOf(t *testing.T, row *messageRow) []ranch.Span {
	t.Helper()
	spans, ok := row.content.(ranch.Spans)
	if !ok {
		t.Fatalf("row content = %#v, want ranch.Spans", row.content)
	}
	return spans.Lines[0]
}

func TestShouldPaintInfoNoticeDimWithoutLabel(t *testing.T) {
	row := noticeRowFor(NoticeInfo)
	if row == nil {
		t.Fatal("renderNotice(info) = nil, want a row")
	}
	spans := spansOf(t, row)
	if len(spans) != 1 || spans[0].Text != "boom" || spans[0].Style.Color != ranch.ColorHex("606060") {
		t.Fatalf("info spans = %+v, want dim \"boom\"", spans)
	}
}

func TestShouldPaintWarnNoticeInWarningColor(t *testing.T) {
	row := noticeRowFor(NoticeWarn)
	if row == nil {
		t.Fatal("renderNotice(warn) = nil, want a row")
	}
	spans := spansOf(t, row)
	if len(spans) != 1 || spans[0].Text != "boom" || spans[0].Style.Color != ranch.ColorHex("FFAA00") {
		t.Fatalf("warn spans = %+v, want warning-colored \"boom\"", spans)
	}
}

func TestShouldPaintErrorNoticeInDangerColor(t *testing.T) {
	row := noticeRowFor(NoticeError)
	if row == nil {
		t.Fatal("renderNotice(error) = nil, want a row")
	}
	spans := spansOf(t, row)
	if len(spans) != 1 || spans[0].Text != "boom" || spans[0].Style.Color != ranch.ColorHex("FF0000") {
		t.Fatalf("error spans = %+v, want danger-colored \"boom\"", spans)
	}
}

func TestShouldReturnNilForEmptyNoticeText(t *testing.T) {
	colors := noticeTestColors()
	if got := renderNotice(Item{Kind: KindNotice, Level: NoticeWarn}, colors); got != nil {
		t.Fatalf("renderNotice(empty) = %#v, want nil", got)
	}
}

func TestShouldAlignNoticeToTheGutterAndWrapSpans(t *testing.T) {
	row := noticeRowFor(NoticeWarn)
	if row.prefix == nil {
		t.Fatal("notice prefix = nil, want the gutter placeholder")
	}
	if got := row.prefix.Measure(ranch.Constraints{}).Width; got != 1 {
		t.Fatalf("notice prefix width = %d, want 1", got)
	}
	system, ok := row.content.(ranch.Spans)
	if !ok || !system.Wrap {
		t.Fatalf("notice content = %#v, want wrapped spans", row.content)
	}
}
