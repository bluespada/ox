package threads

import (
	"strings"
	"testing"

	"github.com/bluespada/ranch/pkg/rentest"
)

func TestShouldRenderTheSurvivingRowsAfterCompactionDropsTheHead(t *testing.T) {
	pane := New(
		Item{Kind: KindNotice, Text: "dropped-one"},
		Item{Kind: KindNotice, Text: "dropped-two"},
		Item{Kind: KindTool, Name: "read", Text: "kept"},
	)
	pane.SetViewport(20)
	h := rentest.Render(t, pane, rentest.Size{Width: 40, Height: 20})
	defer h.Close()
	if !h.WaitText("Ran Read") {
		t.Fatalf("screen = %q, want the kept row", h.Text())
	}

	pane.Compact(2, 500, 120, "summary")
	h.Wait()

	screen := h.Text()
	if strings.Contains(screen, "dropped-one") || strings.Contains(screen, "dropped-two") {
		t.Fatalf("screen = %q, want the dropped rows gone", screen)
	}
	if !strings.Contains(screen, "Ran Read") {
		t.Fatalf("screen = %q, want the kept row still drawn", screen)
	}
}

func TestShouldRenderReplacedRowsAfterReplayWithTheSameCount(t *testing.T) {
	pane := New(Item{Kind: KindNotice, Text: "old-one"})
	pane.SetViewport(20)
	h := rentest.Render(t, pane, rentest.Size{Width: 40, Height: 20})
	defer h.Close()
	if !h.WaitText("old-one") {
		t.Fatalf("screen = %q, want the initial row", h.Text())
	}

	pane.SetItems([]Item{{Kind: KindNotice, Text: "replayed-one"}})
	h.Wait()

	screen := h.Text()
	if strings.Contains(screen, "old-one") {
		t.Fatalf("screen = %q, want the old row gone", screen)
	}
	if !strings.Contains(screen, "replayed-one") {
		t.Fatalf("screen = %q, want the replayed row drawn", screen)
	}
}
