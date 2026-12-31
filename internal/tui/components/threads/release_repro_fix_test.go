package threads

import (
	"testing"

	"github.com/bluespada/ranch/pkg/rentest"
)

func TestShouldNotPanicWhenEditResetsUnusedDocs(t *testing.T) {
	pane := New(Item{Kind: KindUser, Text: "one"})
	pane.SetViewport(0)
	h := rentest.Render(t, pane, rentest.Size{Width: 40, Height: 6})
	defer h.Close()
	if !h.WaitText("one") {
		t.Fatal("screen missing transcript")
	}
	pane.SetItems([]Item{{Kind: KindUser, Text: "two"}})
	if !h.WaitText("two") {
		t.Fatalf("screen = %q, want replaced row", h.Text())
	}
}
