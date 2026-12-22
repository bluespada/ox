package composer

import (
	"testing"

	"github.com/bluespada/ranch"

	"github.com/bluespada/ox/internal/tui/state"
)

func newComposer() (component *Component, store *state.Store) {
	initial := state.New(state.State{})
	return &Component{Store: initial}, initial
}

func TestShouldSubmitTrimmedDraftWhenPlainEnterPressed(t *testing.T) {
	c, store := newComposer()
	state.SetDraft(store, "  hi  ")
	var got string
	c.OnSubmit = func(prompt string) { got = prompt }
	if !c.OnKey(ranch.Key{Code: ranch.KeyEnter}) {
		t.Fatal("OnKey returned false, want handled")
	}
	if got != "hi" {
		t.Fatalf("submitted = %q, want hi", got)
	}
}

func TestShouldSubmitThroughCursorHandlerWhenPlainEnter(t *testing.T) {
	c, store := newComposer()
	state.SetDraft(store, "cursor")
	var got string
	c.OnSubmit = func(prompt string) { got = prompt }
	handler := c.cursorHandler()
	if _, _, err := handler(ranch.Key{Code: ranch.KeyEnter}, 0, 0); err != nil {
		t.Fatalf("cursor handler error = %v, want nil", err)
	}
	if got != "cursor" {
		t.Fatalf("submitted = %q, want cursor", got)
	}
}

func TestShouldIgnoreSubmitWhenDraftBlank(t *testing.T) {
	c, store := newComposer()
	state.SetDraft(store, "   ")
	called := false
	c.OnSubmit = func(string) { called = true }
	if !c.OnKey(ranch.Key{Code: ranch.KeyEnter}) {
		t.Fatal("OnKey returned false, want handled")
	}
	if called {
		t.Fatal("OnSubmit called for a blank draft")
	}
}

func TestShouldLeaveAltEnterUnhandledSoThereIsNoFollowUpKey(t *testing.T) {
	c, _ := newComposer()
	c.OnSubmit = func(string) { t.Fatal("OnSubmit called for alt+enter") }
	if c.OnKey(ranch.Key{Code: ranch.KeyEnter, Mods: ranch.ModAlt}) {
		t.Fatal("OnKey returned true for alt+enter, want unhandled")
	}
}

func TestShouldFlushQueueWhenCtrlDownPressed(t *testing.T) {
	c, store := newComposer()
	c.OnFlush = func() (string, bool) { return "one\ntwo", true }
	if !c.OnKey(ranch.Key{Code: ranch.KeyDown, Mods: ranch.ModCtrl}) {
		t.Fatal("OnKey returned false, want handled")
	}
	if got := store.Get().Draft; got != "one\ntwo" {
		t.Fatalf("draft = %q, want one\\ntwo", got)
	}
}

func TestShouldLeaveDraftAloneWhenFlushFindsNoQueue(t *testing.T) {
	c, store := newComposer()
	state.SetDraft(store, "keep")
	c.OnFlush = func() (string, bool) { return "", false }
	c.OnKey(ranch.Key{Code: ranch.KeyDown, Mods: ranch.ModCtrl})
	if got := store.Get().Draft; got != "keep" {
		t.Fatalf("draft = %q, want keep", got)
	}
}

func TestShouldCancelBusyTurnWhenEscapePressed(t *testing.T) {
	c, store := newComposer()
	state.SetStatus(store, state.Status{Busy: true})
	cancels := 0
	c.OnCancel = func() { cancels++ }
	if !c.OnKey(ranch.Key{Code: ranch.KeyEsc}) {
		t.Fatal("OnKey returned false, want handled")
	}
	if cancels != 1 {
		t.Fatalf("cancels = %d, want 1", cancels)
	}
}

func TestShouldIgnoreEscapeWhenIdle(t *testing.T) {
	c, _ := newComposer()
	cancels := 0
	c.OnCancel = func() { cancels++ }
	if c.OnKey(ranch.Key{Code: ranch.KeyEsc}) {
		t.Fatal("OnKey returned true, want unhandled while idle")
	}
	if cancels != 0 {
		t.Fatalf("cancels = %d, want 0", cancels)
	}
}

func TestShouldClearDraftBeforeCancelingWhenCtrlCPressed(t *testing.T) {
	c, store := newComposer()
	state.SetDraft(store, "draft")
	state.SetStatus(store, state.Status{Busy: true})
	cancels, quits := 0, 0
	c.OnCancel = func() { cancels++ }
	c.OnQuit = func() { quits++ }
	c.OnKey(ranch.Key{Code: ranch.KeyC, Mods: ranch.ModCtrl})
	if got := store.Get().Draft; got != "" {
		t.Fatalf("draft = %q, want cleared", got)
	}
	if cancels != 0 || quits != 0 {
		t.Fatalf("cancels/quits = %d/%d, want 0/0", cancels, quits)
	}
}

func TestShouldCancelBusyTurnAfterCtrlCClearsEmptyDraft(t *testing.T) {
	c, store := newComposer()
	state.SetStatus(store, state.Status{Busy: true})
	cancels, quits := 0, 0
	c.OnCancel = func() { cancels++ }
	c.OnQuit = func() { quits++ }
	c.OnKey(ranch.Key{Code: ranch.KeyC, Mods: ranch.ModCtrl})
	if cancels != 1 || quits != 0 {
		t.Fatalf("cancels/quits = %d/%d, want 1/0", cancels, quits)
	}
}

func TestShouldQuitWhenCtrlCPressedOnEmptyIdleComposer(t *testing.T) {
	c, _ := newComposer()
	quits := 0
	c.OnQuit = func() { quits++ }
	c.OnKey(ranch.Key{Code: ranch.KeyC, Mods: ranch.ModCtrl})
	if quits != 1 {
		t.Fatalf("quits = %d, want 1", quits)
	}
}
