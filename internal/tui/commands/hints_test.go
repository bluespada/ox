package commands

import (
	"strings"
	"testing"

	"github.com/bluespada/ranch/pkg/rentest"
)

func TestShouldPadTheTabHintToATabStop(t *testing.T) {
	h := rentest.Render(t, Hints(), rentest.Size{Width: 40, Height: 2})
	defer h.Close()

	if !h.WaitText("↕ move") || !h.WaitText("↵ run") || !h.WaitText("⇥  complete") {
		t.Fatalf("screen = %q, want the hint row with a two-cell tab hint", h.Text())
	}
	if strings.Contains(h.Text(), "⇥ complete") {
		t.Fatalf("screen = %q, want the tab label pushed one cell past the icon", h.Text())
	}
}
