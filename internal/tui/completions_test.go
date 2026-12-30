package tui

import (
	"strings"
	"testing"

	"github.com/bluespada/ranch"
	"github.com/bluespada/ranch/pkg/rentest"

	tuistate "github.com/bluespada/ox/internal/tui/state"
)

func TestShouldShowSlashCommandsAndAcceptThemWithTab(t *testing.T) {
	app := NewTUI(&Options{})
	h := rentest.Render(t, app, rentest.Size{Width: 80, Height: 20})
	defer h.Close()

	h.Type("/")
	if !h.WaitText("/new") || !h.WaitText("/quit") || !h.WaitText("start a new agent") {
		t.Fatalf("screen = %q, want the slash command menu", h.Text())
	}
	h.Key(ranch.KeyDown)
	h.Key(ranch.KeyTab)
	if got := app.Composer.Draft(); got != "/effort " {
		t.Fatalf("draft = %q, want %q after accepting the second row", got, "/effort ")
	}
}

func TestShouldCloseTheMenuOnEscape(t *testing.T) {
	previousView := tuistate.View.Get()
	t.Cleanup(func() { tuistate.View.Set(previousView) })
	tuistate.View.Update(func(s *tuistate.ViewState) { s.PaneClosedMs = 0 })
	app := NewTUI(&Options{})
	h := rentest.Render(t, app, rentest.Size{Width: 80, Height: 20})
	defer h.Close()

	h.Type("/n")
	if !h.WaitText("start a new agent") {
		t.Fatalf("screen = %q, want the /new row", h.Text())
	}
	h.Key(ranch.KeyEsc)
	if !h.WaitFor(func() bool {
		screen := h.Text()
		return !strings.Contains(screen, "start a new agent")
	}) {
		t.Fatalf("screen = %q, want the menu closed", h.Text())
	}
}

func TestShouldRunTheSelectedCommandWithEnter(t *testing.T) {
	app := NewTUI(&Options{})
	h := rentest.Render(t, app, rentest.Size{Width: 80, Height: 20})
	defer h.Close()

	h.Type("/n")
	if !h.WaitText("start a new agent") {
		t.Fatalf("screen = %q, want the /new row", h.Text())
	}
	h.Key(ranch.KeyEnter)
	if got := app.Composer.Draft(); got != "" {
		t.Fatalf("draft = %q, want empty after Enter runs the selected command", got)
	}
	if len(app.Threads.Snapshot()) != 0 {
		t.Fatalf("transcript = %+v, want the command kept out of the transcript", app.Threads.Snapshot())
	}
}

func TestShouldCompleteTheSelectedCommandWithTab(t *testing.T) {
	app := NewTUI(&Options{})
	h := rentest.Render(t, app, rentest.Size{Width: 80, Height: 20})
	defer h.Close()

	h.Type("/n")
	if !h.WaitText("start a new agent") {
		t.Fatalf("screen = %q, want the /new row", h.Text())
	}
	h.Key(ranch.KeyTab)
	if got := app.Composer.Draft(); got != "/new " {
		t.Fatalf("draft = %q, want %q after Tab completes the menu row", got, "/new ")
	}
}

func TestShouldCoverTheStatusLineWhileTheCompletionMenuIsOpen(t *testing.T) {
	previousUI := tuistate.UI.Get()
	previousOverlay := tuistate.StatusOverlay.Get()
	previousCompletions := tuistate.Completions.Get()
	previousView := tuistate.View.Get()
	t.Cleanup(func() {
		tuistate.View.Set(previousView)
		tuistate.UI.Set(previousUI)
		tuistate.StatusOverlay.Set(previousOverlay)
		tuistate.Completions.Set(previousCompletions)
	})
	tuistate.UI.Set(tuistate.UIState{Model: "openai/gpt", CWD: "/work"})

	app := NewTUI(&Options{})
	h := rentest.Render(t, app, rentest.Size{Width: 80, Height: 20})
	defer h.Close()
	if !h.WaitText("openai/gpt") {
		t.Fatalf("screen = %q, want the status line before the menu opens", h.Text())
	}

	h.Type("/")
	if !h.WaitText("/new") {
		t.Fatalf("screen = %q, want the slash command menu", h.Text())
	}
	if !h.WaitText("run") || !h.WaitText("complete") {
		t.Fatalf("screen = %q, want the command hints in the footer", h.Text())
	}
	if strings.Contains(h.Text(), "openai/gpt") {
		t.Fatalf("screen = %q, want the picker hints in place of the status line", h.Text())
	}

	tuistate.View.Update(func(s *tuistate.ViewState) { s.PaneClosedMs = 0 })
	h.Key(ranch.KeyEsc)
	if !h.WaitText("openai/gpt") {
		t.Fatalf("screen = %q, want the status line back after closing the menu", h.Text())
	}
}
