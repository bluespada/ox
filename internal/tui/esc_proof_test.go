package tui

import (
	"testing"

	"github.com/bluespada/ranch"

	tuistate "github.com/bluespada/ox/internal/tui/state"
)

// A menu reopened inside the grace window must still close on Esc: an open pane
// owns the keyboard, so its Esc binding runs before any grace check matters.
func TestEscClosesAReopenedMenu(t *testing.T) {
	previousView := tuistate.View.Get()
	previousCompletions := tuistate.Completions.Get()
	t.Cleanup(func() {
		tuistate.View.Set(previousView)
		tuistate.Completions.Set(previousCompletions)
	})
	app := NewTUI(&Options{})
	app.Composer.Replace(0, 0, "/n")
	app.queryCompletions(app.Composer.Draft(), app.Composer.Cursor())
	if !app.handleKey(ranch.Key{Code: ranch.KeyEsc}) {
		t.Fatal("first Esc not handled")
	}
	if paneOpen(app) {
		t.Fatal("menu still open after first Esc")
	}
	// Typing is what reopens the menu in practice, and any non-Esc key ends
	// the duplicate-press window, so the next Esc is a fresh press.
	app.handleKey(ranch.Key{Code: 'n'})
	app.Composer.Replace(0, 0, "/n")
	app.queryCompletions(app.Composer.Draft(), app.Composer.Cursor())
	if !paneOpen(app) {
		t.Fatal("menu did not reopen")
	}
	app.handleKey(ranch.Key{Code: ranch.KeyEsc})
	if paneOpen(app) {
		t.Fatal("Esc did not close the reopened menu")
	}
}

// Closing the menu with Tab must not arm the Esc grace window, or the next Esc
// a user presses on purpose is swallowed instead of cancelling the turn.
func TestTabCloseDoesNotArmTheEscGraceWindow(t *testing.T) {
	previousView := tuistate.View.Get()
	t.Cleanup(func() { tuistate.View.Set(previousView) })
	app := NewTUI(&Options{})
	app.Composer.Replace(0, 0, "/n")
	app.queryCompletions(app.Composer.Draft(), app.Composer.Cursor())
	app.handleKey(ranch.Key{Code: ranch.KeyTab})
	if !app.escClosedAt.IsZero() {
		t.Fatalf("Tab close armed the Esc grace window at %v", app.escClosedAt)
	}
}
