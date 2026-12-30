package threads

import (
	"testing"

	"github.com/bluespada/ranch/pkg/rentest"
)

func TestShouldReportNoOverflowWhenTheTranscriptFitsTheViewport(t *testing.T) {
	pane := New(Item{Kind: KindUser, Text: "hi"})
	pane.SetViewport(10)
	h := rentest.Render(t, pane, rentest.Size{Width: 40, Height: 10})
	defer h.Close()
	if !h.WaitText("hi") {
		t.Fatalf("screen = %q, want the row", h.Text())
	}

	if pane.Overflows() {
		t.Fatalf("extent = %d, viewport = %d, want no overflow", pane.extent.Load(), pane.clip.Load())
	}
}

func TestShouldReportOverflowWhenTheTranscriptIsTallerThanTheViewport(t *testing.T) {
	pane := New(
		Item{Kind: KindUser, Text: "one"},
		Item{Kind: KindUser, Text: "two"},
		Item{Kind: KindUser, Text: "three"},
	)
	pane.SetViewport(2)
	h := rentest.Render(t, pane, rentest.Size{Width: 40, Height: 2})
	defer h.Close()
	if !h.WaitFor(func() bool { return pane.extent.Load() > 2 }) {
		t.Fatalf("extent = %d, want more than the 2-row viewport", pane.extent.Load())
	}

	if !pane.Overflows() {
		t.Fatal("Overflows() = false, want true when the extent exceeds the viewport")
	}
}

func TestShouldReportNoOverflowWhenUnclipped(t *testing.T) {
	pane := New(Item{Kind: KindUser, Text: "hi"})
	h := rentest.Render(t, pane, rentest.Size{Width: 40, Height: 2})
	defer h.Close()
	if !h.WaitText("hi") {
		t.Fatalf("screen = %q, want the row", h.Text())
	}
	pane.SetViewport(0)
	h.Wait()

	if pane.Overflows() {
		t.Fatal("Overflows() = true, want false while the transcript is unclipped")
	}
}
