package threads

import (
	"reflect"
	"testing"
)

func TestShouldDropLeadingRowsBeforeTheOpenDeltaKeepsStreaming(t *testing.T) {
	pane := New(Item{Kind: KindUser, Text: "old"})
	pane.StartTurn("new")
	pane.AppendText("partial")

	pane.Compact(1, 500, 120, "summary")

	want := []Item{
		{Kind: KindUser, Text: "new"},
		{Kind: KindAssistant, Text: "partial"},
		{Kind: KindCompaction, TokensBefore: 500, TokensAfter: 120, Text: "summary"},
	}
	if got := pane.Snapshot(); !reflect.DeepEqual(got, want) {
		t.Fatalf("Snapshot() = %+v, want %+v", got, want)
	}
}

func TestShouldDropFrozenAndDeltaRowsWhenCompactionSupersedesBoth(t *testing.T) {
	pane := New(Item{Kind: KindUser, Text: "old"})
	pane.StartTurn("new")
	pane.AppendText("partial")

	pane.Compact(2, 500, 120, "summary")

	want := []Item{
		{Kind: KindAssistant, Text: "partial"},
		{Kind: KindCompaction, TokensBefore: 500, TokensAfter: 120, Text: "summary"},
	}
	if got := pane.Snapshot(); !reflect.DeepEqual(got, want) {
		t.Fatalf("Snapshot() = %+v, want %+v", got, want)
	}
}
