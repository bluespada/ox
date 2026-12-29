package threads

import (
	"reflect"
	"testing"

	"github.com/bluespada/ranch/pkg/rentest"
)

func TestShouldKeepTheSurvivingRowDocWhenCompactionDropsTheHead(t *testing.T) {
	pane := New(
		Item{Kind: KindUser, Text: "dropped"},
		Item{Kind: KindTool, Name: "read", Text: "kept"},
	)
	pane.SetViewport(10)
	h := rentest.Render(t, pane, rentest.Size{Width: 40, Height: 10})
	defer h.Close()
	if !h.WaitText("Ran Read") {
		t.Fatalf("screen = %q, want the kept row", h.Text())
	}

	kept := pane.docs[1]
	pane.Compact(1, 100, 50, "summary")
	h.Wait()

	if got := pane.docs[0]; got != kept {
		t.Fatal("compaction moved the surviving row onto another markdown renderer")
	}
}

func TestShouldKeepTheCommittedRowDocWhenTheNextTurnAppends(t *testing.T) {
	pane := New(Item{Kind: KindUser, Text: "stored"})
	pane.SetViewport(10)
	h := rentest.Render(t, pane, rentest.Size{Width: 40, Height: 10})
	defer h.Close()
	pane.StartTurn("prompt")
	pane.AppendText("answer")
	h.Wait()
	pane.Commit()
	h.Wait()

	answer := pane.docs[2]
	pane.StartTurn("next")
	h.Wait()

	if got := pane.docs[2]; got != answer {
		t.Fatal("starting the next turn dropped the committed answer renderer")
	}
}

func TestShouldKeepTheDocWhenTwoCompactionsLandBeforeAFrame(t *testing.T) {
	pane := New(
		Item{Kind: KindTool, Name: "read", Text: "one"},
		Item{Kind: KindTool, Name: "read", Text: "two"},
		Item{Kind: KindTool, Name: "read", Text: "kept"},
	)
	pane.SetViewport(20)
	h := rentest.Render(t, pane, rentest.Size{Width: 40, Height: 20})
	defer h.Close()
	if !h.WaitText("Ran Read") {
		t.Fatalf("screen = %q, want the kept row", h.Text())
	}

	kept := pane.docs[2]
	pane.Compact(1, 100, 50, "summary-one")
	pane.Compact(1, 100, 50, "summary-two")
	h.Wait()

	if got := pane.docs[0]; got != kept {
		t.Fatal("two compactions before a frame left the kept row on the wrong renderer")
	}
}

func TestShouldDropOnlyTheSummaryDocWhenCompactionDropsTheWholeTranscript(t *testing.T) {
	pane := New(Item{Kind: KindAssistant, Text: "only"})
	pane.SetViewport(20)
	h := rentest.Render(t, pane, rentest.Size{Width: 40, Height: 20})
	defer h.Close()
	if !h.WaitText("only") {
		t.Fatalf("screen = %q, want the only row", h.Text())
	}

	pane.Compact(9, 100, 50, "summary")
	h.Wait()

	if got := pane.Snapshot(); !reflect.DeepEqual(got, []Item{{Kind: KindCompaction, TokensBefore: 100, TokensAfter: 50, Text: "summary"}}) {
		t.Fatalf("Snapshot() = %+v, want only the summary row", got)
	}
	if len(pane.docs) > 1 {
		t.Fatalf("docs = %d, want the cache trimmed to the one summary row", len(pane.docs))
	}
}

func TestShouldDropNoRowWhenCompactionCountIsNegative(t *testing.T) {
	pane := New(
		Item{Kind: KindNotice, Text: "one"},
		Item{Kind: KindNotice, Text: "two"},
	)
	pane.SetViewport(20)
	h := rentest.Render(t, pane, rentest.Size{Width: 40, Height: 20})
	defer h.Close()
	if !h.WaitText("two") {
		t.Fatalf("screen = %q, want both rows", h.Text())
	}

	pane.Compact(-3, 100, 50, "summary")
	h.Wait()

	want := []Item{
		{Kind: KindNotice, Text: "one"},
		{Kind: KindNotice, Text: "two"},
		{Kind: KindCompaction, TokensBefore: 100, TokensAfter: 50, Text: "summary"},
	}
	if got := pane.Snapshot(); !reflect.DeepEqual(got, want) {
		t.Fatalf("Snapshot() = %+v, want %+v", got, want)
	}
}

func TestShouldResetRowCachesWhenCompactionFollowsAReplay(t *testing.T) {
	pane := New(
		Item{Kind: KindNotice, Text: "old-one"},
		Item{Kind: KindNotice, Text: "old-two"},
	)
	pane.SetViewport(20)
	h := rentest.Render(t, pane, rentest.Size{Width: 40, Height: 20})
	defer h.Close()
	if !h.WaitText("old-two") {
		t.Fatalf("screen = %q, want the old rows", h.Text())
	}

	pane.SetItems([]Item{
		{Kind: KindNotice, Text: "new-one"},
		{Kind: KindNotice, Text: "kept"},
	})
	pane.Compact(1, 100, 50, "summary")
	h.Wait()

	if got := pane.docs[0]; got == nil {
		t.Fatal("docs[0] = nil, want a fresh renderer for the post-replay row")
	}
	if !h.WaitFor(func() bool { return pane.extent.Load() > 0 }) {
		t.Fatalf("extent = %d, want the compacted transcript measured", pane.extent.Load())
	}
}
