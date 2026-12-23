package sessions

import (
	"strings"
	"testing"

	"github.com/bluespada/ranch"
	"github.com/bluespada/ranch/pkg/rentest"

	"github.com/bluespada/ox/internal/tui/state"
)

func pickerItems() []state.SessionItem {
	return []state.SessionItem{
		{ID: "abc111", CWD: "/work/ox", Preview: "fix the parser", UpdatedAt: "2026-12-20T00:00:00Z", Age: "1h", Turns: 17},
		{ID: "def222", CWD: "/work/zeta", Preview: "resume me", UpdatedAt: "2026-12-20T01:00:00Z", Age: "4h", Turns: 1},
	}
}

func openedPicker(t *testing.T) (*Component, *state.Store) {
	t.Helper()
	store := state.New(state.State{})
	state.OpenSessions(store, pickerItems())
	comp := &Component{
		Store: store,
		Sessions: func(tab int, query string) []state.SessionItem {
			if query == "" {
				return pickerItems()
			}
			out := make([]state.SessionItem, 0)
			for _, item := range pickerItems() {
				if strings.Contains(item.Preview, query) {
					out = append(out, item)
				}
			}
			return out
		},
	}
	return comp, store
}

func TestShouldRenderHeaderTabsAndRowsWhenPickerOpen(t *testing.T) {
	comp, _ := openedPicker(t)
	h := rentest.Render(t, comp, rentest.Size{Width: 100, Height: 16})
	defer h.Close()
	text := h.Text()
	for _, want := range []string{"Sessions 2", "[Current workspace]", "All workspaces", "→ fix the parser", "17 turns", "  resume me", "zeta · 4h · 1 turn", "↑↓ navigate     tab scope     enter resume     esc close"} {
		if !strings.Contains(text, want) {
			t.Fatalf("screen = %q, want %q", text, want)
		}
	}
}

func TestShouldHideWhenPickerClosed(t *testing.T) {
	store := state.New(state.State{})
	comp := &Component{Store: store}
	if el := comp.Render(); el != nil {
		t.Fatalf("Render = %#v, want nil when the picker is closed", el)
	}
}

func TestShouldResumeSelectedSessionWhenEnterPressed(t *testing.T) {
	comp, _ := openedPicker(t)
	var chosen string
	comp.OnResume = func(id string) { chosen = id }
	comp.OnKey(ranch.Key{Code: ranch.KeyDown})
	if !comp.OnKey(ranch.Key{Code: ranch.KeyEnter}) {
		t.Fatal("Enter not handled")
	}
	if chosen != "def222" {
		t.Fatalf("chosen = %q, want def222", chosen)
	}
	if comp.Store.Get().Sessions.Open {
		t.Fatal("picker still open after Enter, want closed")
	}
}

func TestShouldClosePickerWhenEscapePressed(t *testing.T) {
	comp, _ := openedPicker(t)
	if !comp.OnKey(ranch.Key{Code: ranch.KeyEsc}) {
		t.Fatal("Escape not handled")
	}
	if comp.Store.Get().Sessions.Open {
		t.Fatal("picker still open after Escape")
	}
}

func TestShouldFilterAndSwitchTabWhenTypingAndTabbing(t *testing.T) {
	comp, store := openedPicker(t)
	for _, text := range []string{"r", "e", "s"} {
		comp.OnKey(ranch.Key{Code: ranch.KeyR, Text: text})
	}
	picker := store.Get().Sessions
	if picker.Query != "res" || len(picker.Items) != 1 || picker.Items[0].ID != "def222" {
		t.Fatalf("picker = %+v, want only the resume session", picker)
	}
	comp.OnKey(ranch.Key{Code: ranch.KeyTab})
	if got := store.Get().Sessions.Tab; got != 1 {
		t.Fatalf("tab = %d, want 1", got)
	}
}
