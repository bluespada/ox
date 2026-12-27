package statusline

import (
	"strings"
	"testing"

	"github.com/bluespada/ranch"
	"github.com/bluespada/ranch/pkg/rentest"

	tuistate "github.com/bluespada/ox/internal/tui/state"
)

func TestShouldCoverAndRevealTheStatusLine(t *testing.T) {
	previousUI := tuistate.UI.Get()
	previousOverlay := tuistate.StatusOverlay.Get()
	t.Cleanup(func() {
		tuistate.UI.Set(previousUI)
		tuistate.StatusOverlay.Set(previousOverlay)
	})
	tuistate.UI.Set(tuistate.UIState{Model: "openai/gpt", CWD: "/work"})

	line := New()
	h := rentest.Render(t, line, rentest.Size{Width: 40, Height: 2})
	defer h.Close()
	if !h.WaitText("openai/gpt") {
		t.Fatalf("screen = %q, want the status line", h.Text())
	}

	SetOverlay(ranch.Text{Child: "hint row"})
	if !Covered() {
		t.Fatal("Covered() = false, want true after SetOverlay")
	}
	if !h.WaitText("hint row") {
		t.Fatalf("screen = %q, want the overlay element in place of the status line", h.Text())
	}
	if strings.Contains(h.Text(), "openai/gpt") {
		t.Fatalf("screen = %q, want the status line hidden while covered", h.Text())
	}

	ClearOverlay()
	if Covered() {
		t.Fatal("Covered() = true, want false after ClearOverlay")
	}
	if !h.WaitText("openai/gpt") {
		t.Fatalf("screen = %q, want the status line back", h.Text())
	}
}
