package threads

import (
	"testing"

	"github.com/bluespada/ranch/pkg/rentest"
)

func manyRows(n int) []Item {
	items := make([]Item, n)
	for i := range items {
		items[i] = Item{Kind: KindUser, Text: "row"}
	}
	return items
}

func TestShouldReportNoOverflowWhenTheTranscriptFitsTheTerminal(t *testing.T) {
	pane := New(Item{Kind: KindUser, Text: "hi"})
	h := rentest.Render(t, pane, rentest.Size{Width: 40, Height: 10})
	defer h.Close()
	if !h.WaitText("hi") {
		t.Fatalf("screen = %q, want the row", h.Text())
	}
	if !h.WaitFor(func() bool { return pane.extent.Load() > 0 }) {
		t.Fatalf("extent = %d, want the transcript measured", pane.extent.Load())
	}

	if pane.Overflows() {
		t.Fatalf("extent = %d, want no overflow within the terminal", pane.extent.Load())
	}
}

func TestShouldReportOverflowWhenTheTranscriptIsTallerThanTheTerminal(t *testing.T) {
	pane := New(manyRows(6)...)
	h := rentest.Render(t, pane, rentest.Size{Width: 40, Height: 2})
	defer h.Close()
	if !h.WaitFor(func() bool { return pane.extent.Load() > 2 }) {
		t.Fatalf("extent = %d, want more than the 2-row terminal", pane.extent.Load())
	}

	if !pane.Overflows() {
		t.Fatal("Overflows() = false, want true when the extent exceeds the terminal height")
	}
}

func TestShouldReportOverflowWhenUnclippedButTallerThanTheTerminal(t *testing.T) {
	pane := New(manyRows(6)...)
	h := rentest.Render(t, pane, rentest.Size{Width: 40, Height: 2})
	defer h.Close()
	if !h.WaitFor(func() bool { return pane.extent.Load() > 2 }) {
		t.Fatalf("extent = %d, want more than the 2-row terminal", pane.extent.Load())
	}

	if !pane.Overflows() {
		t.Fatal("Overflows() = false, want true when the unclipped transcript exceeds the terminal height")
	}
}
