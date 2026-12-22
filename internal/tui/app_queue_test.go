package tui

import (
	"testing"

	"github.com/bluespada/ranch"

	"github.com/bluespada/ox/internal/tui/state"
)

func TestAppRestoresEveryQueuedMessageToDraftOnCtrlDown(t *testing.T) {
	app := newTestApp(t, Options{})
	store := app.Store
	app.OnSubmit = func(string) {}
	state.Enqueue(store, "one", "steer")
	state.Enqueue(store, "two", "followup")
	app.OnFlush = func() (string, bool) {
		return "one\ntwo", true
	}
	h := renderScreen(t, app, 60, 12)

	h.Press(ranch.Key{Code: ranch.KeyDown, Mods: ranch.ModCtrl})
	if got := store.Get().Draft; got != "one\ntwo" {
		t.Fatalf("draft = %q, want one and two returned", got)
	}
}
