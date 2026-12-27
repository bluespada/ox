package threads

import (
	"testing"

	"github.com/bluespada/ranch/pkg/rentest"
)

func TestShouldFollowTheTailUntilTheUserScrolls(t *testing.T) {
	pane := New(Item{Kind: KindUser, Text: "one"})
	pane.SetViewport(4)
	h := rentest.Render(t, pane, rentest.Size{Width: 40, Height: 4})
	defer h.Close()

	for _, text := range []string{"two", "three", "four"} {
		pane.Append(Item{Kind: KindUser, Text: text})
	}
	if !h.WaitFor(func() bool { return pane.offset.Get() == 4 }) {
		t.Logf("extent=%d clip=%d screen=%q offset=%d", pane.extent.Load(), pane.clip.Load(), h.Text(), pane.offset.Get())
		t.Fatalf("offset = %d, want 4 at the tail", pane.offset.Get())
	}

	pane.offset.Set(1)
	pane.Append(Item{Kind: KindUser, Text: "five"})
	if !h.WaitFor(func() bool { return pane.extent.Load() == 10 }) {
		t.Fatalf("extent = %d, want 10 after the appended row", pane.extent.Load())
	}
	if got := pane.offset.Get(); got != 1 {
		t.Fatalf("offset = %d, want the scrolled position 1 kept", got)
	}

	pane.offset.Set(6)
	pane.Append(Item{Kind: KindUser, Text: "six"})
	if !h.WaitFor(func() bool { return pane.offset.Get() == 8 }) {
		t.Fatalf("offset = %d, want 8 after scrolling back to the tail", pane.offset.Get())
	}
}
