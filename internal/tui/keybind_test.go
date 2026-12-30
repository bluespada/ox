package tui

import (
	"testing"

	"github.com/bluespada/ranch"

	tuistate "github.com/bluespada/ox/internal/tui/state"
)

func TestShouldKeepTheEscCancelBindingClosedWhileTheCompletionMenuIsOpen(t *testing.T) {
	previousView := tuistate.View.Get()
	previousIndicator := tuistate.Indicator.Get()
	t.Cleanup(func() {
		tuistate.View.Set(previousView)
		tuistate.Indicator.Set(previousIndicator)
	})
	tuistate.View.Update(func(s *tuistate.ViewState) { s.PaneClosedMs = 0 })
	app := NewTUI(&Options{})
	app.Composer.Replace(0, 0, "/n")
	app.queryCompletions(app.Composer.Draft(), app.Composer.Cursor())

	if !app.handleKey(ranch.Key{Code: ranch.KeyEsc}) {
		t.Fatal("Esc with the menu open was not consumed by the menu binding")
	}
	if _, open := app.shell.Completions.Selected(); open {
		t.Fatal("completion menu still open after Esc, want it closed")
	}
}

func TestShouldNotClaimAKeyNoBindingMatches(t *testing.T) {
	app := NewTUI(&Options{})

	if app.handleKey(ranch.Key{Code: ranch.KeyA}) {
		t.Fatal("handleKey(plain a) = true, want false so the composer edits the draft")
	}
	if app.handleKey(ranch.Key{Code: ranch.KeyO, Mods: ranch.ModCtrl, Kind: ranch.KeyRelease}) {
		t.Fatal("handleKey(Ctrl+O release) = true, want release ignored")
	}
}

func TestShouldIgnoreModifiersOtherThanTheBoundOnes(t *testing.T) {
	previousView := tuistate.View.Get()
	t.Cleanup(func() { tuistate.View.Set(previousView) })

	app := NewTUI(&Options{})
	if app.handleKey(ranch.Key{Code: ranch.KeyO, Mods: ranch.ModCtrl | ranch.ModAlt}) {
		t.Fatal("handleKey(Ctrl+Alt+O) = true, want only the exact Ctrl+O chord to bind")
	}
}

func TestShouldNotRepeatAToggleBindingOnKeyRepeat(t *testing.T) {
	previousView := tuistate.View.Get()
	t.Cleanup(func() { tuistate.View.Set(previousView) })
	tuistate.View.Set(tuistate.ViewState{})

	app := NewTUI(&Options{})
	if !app.handleKey(ranch.Key{Code: ranch.KeyO, Mods: ranch.ModCtrl}) {
		t.Fatal("Ctrl+O press = unhandled, want the toggle")
	}
	if !app.handleKey(ranch.Key{Code: ranch.KeyO, Mods: ranch.ModCtrl, Kind: ranch.KeyRepeat}) {
		t.Fatal("Ctrl+O repeat = unhandled, want the key consumed without toggling")
	}
	if !tuistate.View.Get().ToolsExpanded {
		t.Fatal("ToolsExpanded = false, want the repeat to leave the toggle on")
	}
}

func TestShouldNotCancelWhileTheResumePickerOwnsEscape(t *testing.T) {
	previousSessions := tuistate.Sessions.Get()
	previousIndicator := tuistate.Indicator.Get()
	t.Cleanup(func() {
		tuistate.Sessions.Set(previousSessions)
		tuistate.Indicator.Set(previousIndicator)
	})
	previousView := tuistate.View.Get()
	t.Cleanup(func() { tuistate.View.Set(previousView) })
	tuistate.View.Update(func(s *tuistate.ViewState) { s.PaneClosedMs = 0 })
	tuistate.Sessions.Set(tuistate.SessionsState{Open: true})
	tuistate.Indicator.Set(tuistate.IndicatorState{Active: true})

	app := NewTUI(&Options{})
	if !app.handleKey(ranch.Key{Code: ranch.KeyEsc}) {
		t.Fatal("Esc with the picker open = unhandled, want the close binding")
	}
	if tuistate.Sessions.Get().Open {
		t.Fatal("picker still open after Esc")
	}
	if !tuistate.Indicator.Get().Active {
		t.Fatal("indicator stopped after the Esc that closed the picker, want the turn still running")
	}
}
