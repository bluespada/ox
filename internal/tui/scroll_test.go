package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/bluespada/ox/internal/tui/state"
)

// Contract: a wheel scroll up survives a resize and a later entry landing in
// the transcript instead of the view jumping back to the bottom.
func TestScrollStaysUpAcrossResizeAndNewEntry(t *testing.T) {
	app := newTestApp(t, Options{})
	store := app.Store
	for i := 0; i < 30; i++ {
		state.Note(store, fmt.Sprintf("note %02d\nsecond line", i))
	}
	h := renderScreen(t, app, 60, 12)
	h.Wait()
	initial := h.Text()
	if !strings.Contains(initial, "note 29") {
		t.Fatalf("initial view not at the bottom:\n%s", initial)
	}
	h.WheelAt(10, 4, -3)
	h.Wait()
	scrolled := h.Text()
	if scrolled == initial {
		t.Fatalf("wheel did not scroll up:\n%s", scrolled)
	}
	h.Resize(60, 13)
	h.Wait()
	after := h.Text()
	if !strings.Contains(after, "note 27") {
		t.Fatalf("scroll position lost after resize:\n%s", after)
	}
	state.Note(store, "NEW ENTRY")
	h.Wait()
	afterNote := h.Text()
	if strings.Contains(afterNote, "NEW ENTRY") || !strings.Contains(afterNote, "note 27") {
		t.Fatalf("view jumped after a new entry:\n%s", afterNote)
	}
}
