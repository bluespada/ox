package tui

import (
	"testing"

	"github.com/bluespada/ranch"

	tuistate "github.com/bluespada/ox/internal/tui/state"
)

// Enter on /resume closes the completion menu and opens the session picker in
// one key press. The first Esc inside the picker must close it.
func TestFirstEscClosesAPickerOpenedFromTheMenu(t *testing.T) {
	previousView := tuistate.View.Get()
	previousSessions := tuistate.Sessions.Get()
	t.Cleanup(func() {
		tuistate.View.Set(previousView)
		tuistate.Sessions.Set(previousSessions)
	})
	tuistate.Sessions.Update(func(s *tuistate.SessionsState) { s.Open = false })
	app := NewTUI(&Options{})
	app.Composer.Replace(0, 0, "/resume")
	app.queryCompletions(app.Composer.Draft(), app.Composer.Cursor())
	if !tuistate.Completions.Get().Open {
		t.Fatal("completion menu not open")
	}
	if !app.handleKey(ranch.Key{Code: ranch.KeyEnter}) {
		t.Fatal("Enter not handled")
	}
	if !tuistate.Sessions.Get().Open {
		t.Fatal("resume picker not open after Enter on /resume")
	}
	if !paneOpen(app) {
		t.Fatal("paneOpen = false with the resume picker open")
	}
	app.handleKey(ranch.Key{Code: ranch.KeyEsc})
	if tuistate.Sessions.Get().Open {
		t.Fatal("first Esc did not close the resume picker")
	}
	if paneOpen(app) {
		t.Fatal("paneOpen = true after Esc closed the resume picker")
	}
}

// An open picker owns every key: a key it does not bind must not fall through
// and edit the draft behind it.
func TestOpenPickerSwallowsUnboundKeys(t *testing.T) {
	previousSessions := tuistate.Sessions.Get()
	t.Cleanup(func() { tuistate.Sessions.Set(previousSessions) })
	tuistate.Sessions.Update(func(s *tuistate.SessionsState) { s.Open = true })
	app := NewTUI(&Options{})
	app.Composer.Replace(0, 0, "keep")

	if !app.handleKey(ranch.Key{Code: 'x'}) {
		t.Fatal("a letter key was not consumed by the open picker")
	}
	if got := app.Composer.Draft(); got != "keep" {
		t.Fatalf("draft = %q, want unchanged %q", got, "keep")
	}
	// A global binding stays closed while the picker is open: the key is
	// swallowed with the rest of the modal's keys, and the toggle does not
	// flip.
	before := tuistate.View.Get().ToolsExpanded
	app.handleKey(ranch.Key{Code: ranch.KeyO, Mods: ranch.ModCtrl})
	if tuistate.View.Get().ToolsExpanded != before {
		t.Fatal("Ctrl+O toggled tools while the picker was open")
	}
}
