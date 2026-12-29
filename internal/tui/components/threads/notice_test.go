package threads

import (
	"reflect"
	"testing"
)

func TestShouldStoreANoticeInTheFrozenTranscriptWhenNoDeltaIsOpen(t *testing.T) {
	pane := New(Item{Kind: KindUser, Text: "hi"})

	pane.Notify(NoticeWarn, "aborted")

	want := []Item{
		{Kind: KindUser, Text: "hi"},
		{Kind: KindNotice, Level: NoticeWarn, Text: "aborted"},
	}
	if got := pane.Snapshot(); !reflect.DeepEqual(got, want) {
		t.Fatalf("Snapshot() = %+v, want %+v", got, want)
	}
}

func TestShouldAppendANoticeToTheDeltaWhileAStreamIsOpen(t *testing.T) {
	pane := New(Item{Kind: KindUser, Text: "hi"})
	pane.AppendText("partial")

	pane.Notify(NoticeError, "boom")

	want := []Item{
		{Kind: KindUser, Text: "hi"},
		{Kind: KindAssistant, Text: "partial"},
		{Kind: KindNotice, Level: NoticeError, Text: "boom"},
	}
	if got := pane.Snapshot(); !reflect.DeepEqual(got, want) {
		t.Fatalf("Snapshot() = %+v, want %+v", got, want)
	}
}

func TestShouldIgnoreAnEmptyNoticeText(t *testing.T) {
	pane := New(Item{Kind: KindUser, Text: "hi"})

	pane.Notify(NoticeInfo, "")

	want := []Item{{Kind: KindUser, Text: "hi"}}
	if got := pane.Snapshot(); !reflect.DeepEqual(got, want) {
		t.Fatalf("Snapshot() = %+v, want %+v", got, want)
	}
}
