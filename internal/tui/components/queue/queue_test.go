package queue

import (
	"strings"
	"testing"

	"github.com/bluespada/ranch/pkg/rentest"

	tuistate "github.com/bluespada/ox/internal/tui/state"
)

func resetQueue(t *testing.T) {
	t.Helper()
	previous := tuistate.Queue.Get()
	t.Cleanup(func() { tuistate.Queue.Set(previous) })
	tuistate.Queue.Set(tuistate.QueueState{})
}

func TestShouldDrawOneGlyphLinePerEntryPlusHint(t *testing.T) {
	resetQueue(t)
	tuistate.Queue.Set(tuistate.QueueState{Items: []string{"first prompt", "second prompt", "third prompt"}})

	h := rentest.Render(t, New(), rentest.Size{Width: 60, Height: 4})
	defer h.Close()

	want := []string{
		"┋ first prompt",
		"┋ second prompt",
		"┋ third prompt",
		"┋ (ctrl+↓ to edit all queue messages)",
	}
	lines := h.Lines()
	for i, row := range want {
		if !strings.HasPrefix(strings.TrimRight(lines[i], " "), row) {
			t.Fatalf("line %d = %q, want prefix %q", i, lines[i], row)
		}
	}
}

func TestShouldRenderNilWhenQueueIsEmpty(t *testing.T) {
	resetQueue(t)

	if el := New().Render(); el != nil {
		t.Fatalf("Render() = %#v, want nil so the shell gives the rows back", el)
	}
}

func TestShouldClipALongEntryToItsLineWithEllipsis(t *testing.T) {
	resetQueue(t)
	tuistate.Queue.Set(tuistate.QueueState{Items: []string{strings.Repeat("word ", 30)}})

	h := rentest.Render(t, New(), rentest.Size{Width: 30, Height: 2})
	defer h.Close()

	first := strings.TrimRight(h.Lines()[0], " ")
	if !strings.HasPrefix(first, "┋ ") {
		t.Fatalf("line 0 = %q, want the glyph prefix", first)
	}
	if !strings.HasSuffix(first, "…") {
		t.Fatalf("line 0 = %q, want an ellipsis when the entry overflows", first)
	}
	if strings.Count(h.Text(), "┋") != 2 {
		t.Fatalf("screen = %q, want one glyph per entry and one for the hint", h.Text())
	}
}
