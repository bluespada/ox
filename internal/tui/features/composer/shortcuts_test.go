package composer

import (
	"testing"

	"github.com/bluespada/ranch"

	"github.com/bluespada/ox/internal/tui/state"
)

func TestShouldToggleShortcutsWhenQuestionTypedWithEmptyDraft(t *testing.T) {
	c, store := newComposer()
	handler := c.cursorHandler()
	if _, _, err := handler(ranch.Key{Code: '?'}, 0, 0); err != nil {
		t.Fatalf("cursor handler error = %v, want the key consumed", err)
	}
	if !store.Get().Shortcuts {
		t.Fatal("Shortcuts = false, want the panel open")
	}
	handler(ranch.Key{Code: '?'}, 0, 0)
	if store.Get().Shortcuts {
		t.Fatal("Shortcuts = true, want the panel closed on the second ?")
	}
	if got := store.Get().Draft; got != "" {
		t.Fatalf("draft = %q, want ? not inserted into the draft", got)
	}
}

func TestShouldTypeQuestionMarkWhenDraftHasText(t *testing.T) {
	c, store := newComposer()
	state.SetDraft(store, "hi")
	if _, _, err := c.cursorHandler()(ranch.Key{Code: '?'}, 0, 0); err == nil {
		t.Fatal("cursor handler consumed ?, want it to reach the input as text")
	}
}

func TestShouldCloseShortcutsWhenEscapePressed(t *testing.T) {
	c, store := newComposer()
	state.ToggleShortcuts(store)
	if !c.OnKey(ranch.Key{Code: ranch.KeyEsc}) {
		t.Fatal("OnKey returned false for escape, want handled to close the panel")
	}
	if store.Get().Shortcuts {
		t.Fatal("Shortcuts = true, want closed")
	}
}
