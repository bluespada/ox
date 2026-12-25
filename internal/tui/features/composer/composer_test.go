package composer

import (
	"testing"

	"github.com/bluespada/ranch"

	"github.com/bluespada/ox/internal/tui/complete"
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

func TestShouldOnlyDismissMenuWhenEscapePressedWhileBusy(t *testing.T) {
	c, store := menuComposer()
	state.SetStatus(store, state.Status{Busy: true})
	openMenu(t, c, store, "/")
	cancels := 0
	c.OnCancel = func() { cancels++ }
	if !c.OnKey(ranch.Key{Code: ranch.KeyEsc}) {
		t.Fatal("OnKey returned false for escape with the menu open, want handled to dismiss it")
	}
	if len(store.Get().Menu.Items) != 0 {
		t.Fatal("menu still open after first escape")
	}
	if cancels != 0 {
		t.Fatalf("cancels = %d, want 0: the first escape must only dismiss the menu", cancels)
	}
	if !c.OnKey(ranch.Key{Code: ranch.KeyEsc}) {
		t.Fatal("OnKey returned false for the second escape, want handled to cancel")
	}
	if cancels != 1 {
		t.Fatalf("cancels = %d, want 1 once the menu was already dismissed", cancels)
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

func menuComposer() (component *Component, store *state.Store) {
	store = state.New(state.State{})
	component = &Component{
		Store: store,
		Sources: complete.Sources{
			Commands: []state.Completion{
				{Value: "help", Label: "help"},
				{Value: "model", Label: "model"},
			},
			Skills: []state.Completion{{Value: "research", Label: "$research"}},
		},
	}
	return component, store
}

// openMenu seeds the draft and caret the way an edit does, then refreshes the
// menu; the input engine's Edit callback refreshes the same way.
func openMenu(t *testing.T, c *Component, store *state.Store, draft string) {
	t.Helper()
	state.SetDraft(store, draft)
	state.SetCursor(store, ranch.InputCursor{X: len([]rune(draft))})
	c.refresh()
}

func TestShouldOpenMenuWhenSlashTyped(t *testing.T) {
	c, store := menuComposer()
	openMenu(t, c, store, "/")
	if len(store.Get().Menu.Items) != 2 {
		t.Fatalf("menu items = %+v, want help and model", store.Get().Menu.Items)
	}
}

func TestShouldAcceptSelectedCompletionWhenTabPressed(t *testing.T) {
	c, store := menuComposer()
	openMenu(t, c, store, "/he")
	if !c.OnKey(ranch.Key{Code: ranch.KeyTab}) {
		t.Fatal("OnKey returned false for tab, want handled")
	}
	if got := store.Get().Draft; got != "/help " {
		t.Fatalf("draft = %q, want /help with a trailing space", got)
	}
	if len(store.Get().Menu.Items) != 0 {
		t.Fatalf("menu items = %+v, want closed after accept", store.Get().Menu.Items)
	}
}

func TestShouldMoveSelectionWhenArrowPressedWithMenuOpen(t *testing.T) {
	c, store := menuComposer()
	openMenu(t, c, store, "/")
	if !c.OnKey(ranch.Key{Code: ranch.KeyDown}) {
		t.Fatal("OnKey returned false for down, want handled")
	}
	if got := store.Get().Menu.Selected; got != 1 {
		t.Fatalf("selected = %d, want 1 after one down", got)
	}
	if !c.OnKey(ranch.Key{Code: ranch.KeyUp}) {
		t.Fatal("OnKey returned false for up, want handled")
	}
	if got := store.Get().Menu.Selected; got != 0 {
		t.Fatalf("selected = %d, want 0 after one up", got)
	}
}

func TestShouldSubmitOnEnterWhenMenuClosed(t *testing.T) {
	c, store := menuComposer()
	state.SetDraft(store, "plain")
	got := ""
	c.OnSubmit = func(prompt string) { got = prompt }
	handler := c.cursorHandler()
	if _, _, err := handler(ranch.Key{Code: ranch.KeyEnter}, 0, 0); err != nil {
		t.Fatalf("cursor handler error = %v, want nil", err)
	}
	if got != "plain" {
		t.Fatalf("submitted = %q, want plain", got)
	}
}

func TestShouldDismissMenuWhenEscapePressed(t *testing.T) {
	c, store := menuComposer()
	openMenu(t, c, store, "/")
	if !c.OnKey(ranch.Key{Code: ranch.KeyEsc}) {
		t.Fatal("OnKey returned false for escape, want handled to close the menu")
	}
	if len(store.Get().Menu.Items) != 0 {
		t.Fatalf("menu items = %+v, want dismissed", store.Get().Menu.Items)
	}
}

func TestShouldCloseMenuWhenTokenNoLongerCompletes(t *testing.T) {
	c, store := menuComposer()
	openMenu(t, c, store, "/")
	state.SetDraft(store, "/help ")
	state.SetCursor(store, ranch.InputCursor{X: 6})
	c.refresh()
	if len(store.Get().Menu.Items) != 0 {
		t.Fatalf("menu items = %+v, want closed after the token ends", store.Get().Menu.Items)
	}
}

func TestShouldCompleteSkillWhenDollarTokenTyped(t *testing.T) {
	c, store := menuComposer()
	openMenu(t, c, store, "$re")
	c.OnKey(ranch.Key{Code: ranch.KeyTab})
	if got := store.Get().Draft; got != "$research " {
		t.Fatalf("draft = %q, want $research with a trailing space", got)
	}
}

func TestShouldExecuteSelectedCommandDirectlyWhenEnterPressedOnCommandMenu(t *testing.T) {
	c, store := menuComposer()
	openMenu(t, c, store, "/")
	got := ""
	c.OnSubmit = func(prompt string) { got = prompt }
	handler := c.cursorHandler()
	if _, _, err := handler(ranch.Key{Code: ranch.KeyEnter}, 0, 0); err != nil {
		t.Fatalf("cursor handler error = %v, want handled", err)
	}
	if got != "/help" {
		t.Fatalf("submitted = %q, want /help run directly without completing first", got)
	}
	if len(store.Get().Menu.Items) != 0 {
		t.Fatalf("menu = %+v, want closed after the command ran", store.Get().Menu.Items)
	}
}

func TestShouldCompleteSkillInsteadOfSubmittingWhenEnterPressedOnSkillMenu(t *testing.T) {
	c, store := menuComposer()
	openMenu(t, c, store, "$re")
	submitted := false
	c.OnSubmit = func(string) { submitted = true }
	handler := c.cursorHandler()
	if _, _, err := handler(ranch.Key{Code: ranch.KeyEnter}, 0, 0); err != nil {
		t.Fatalf("cursor handler error = %v, want handled", err)
	}
	if submitted {
		t.Fatal("OnSubmit called for a skill completion, want it inserted into the draft")
	}
	if got := store.Get().Draft; got != "$research " {
		t.Fatalf("draft = %q, want the skill completed into the draft", got)
	}
}

func TestShouldRunSelectedCommandWhenEnterReachesOnKeyWithMenuOpen(t *testing.T) {
	c, store := menuComposer()
	openMenu(t, c, store, "/")
	got := ""
	c.OnSubmit = func(prompt string) { got = prompt }
	if !c.OnKey(ranch.Key{Code: ranch.KeyEnter}) {
		t.Fatal("OnKey returned false for enter, want handled")
	}
	if got != "/help" {
		t.Fatalf("submitted = %q, want /help", got)
	}
}
