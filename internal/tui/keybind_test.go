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
