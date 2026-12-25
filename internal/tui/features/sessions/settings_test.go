package sessions

import (
	"strings"
	"testing"

	"github.com/bluespada/ranch"
	"github.com/bluespada/ranch/pkg/rentest"

	"github.com/bluespada/ox/internal/tui/state"
)

func settingsPicker(t *testing.T) (*Component, *state.Store) {
	t.Helper()
	store := state.New(state.State{})
	state.OpenSessions(store, []state.SessionItem{
		{ID: "abc111", CWD: "/work/ox", Preview: "fix the parser", Age: "1h", Turns: 17, Model: "acme/fast", Effort: "high"},
		{ID: "def222", CWD: "/work/zeta", Preview: "resume me", Age: "4h", Turns: 1},
	})
	comp := &Component{
		Store:    store,
		Sessions: func(int, string) []state.SessionItem { return store.Get().Sessions.Items },
	}
	return comp, store
}

func TestShouldDrawSavedModelAndEffortWhenSessionHasThem(t *testing.T) {
	comp, _ := settingsPicker(t)
	h := rentest.Render(t, comp, rentest.Size{Width: 120, Height: 16})
	defer h.Close()
	if got := h.Text(); !strings.Contains(got, "acme/fast · high") {
		t.Fatalf("screen = %q, want the saved model and effort", got)
	}
}

func TestShouldDrawNoModelColumnWhenNoSessionSavedSettings(t *testing.T) {
	store := state.New(state.State{})
	state.OpenSessions(store, []state.SessionItem{
		{ID: "abc111", CWD: "/work/ox", Preview: "fix the parser", Age: "1h", Turns: 17},
	})
	comp := &Component{Store: store}
	h := rentest.Render(t, comp, rentest.Size{Width: 120, Height: 16})
	defer h.Close()
	if got := h.Text(); !strings.Contains(got, "ox · 1h · 17 turns") {
		t.Fatalf("screen = %q, want the cluster without an empty model column", got)
	}
}

func TestShouldHideModelColumnWhenRowIsNarrow(t *testing.T) {
	comp, _ := settingsPicker(t)
	h := rentest.Render(t, comp, rentest.Size{Width: 60, Height: 16})
	defer h.Close()
	if got := h.Text(); strings.Contains(got, "acme/fast") {
		t.Fatalf("screen = %q, want the model column dropped on a narrow row", got)
	}
}

func TestShouldKeepPickerResumableWhenSettingsDrawn(t *testing.T) {
	comp, _ := settingsPicker(t)
	var chosen string
	comp.OnResume = func(id string) { chosen = id }
	if !comp.OnKey(ranch.Key{Code: ranch.KeyEnter}) {
		t.Fatal("Enter not handled")
	}
	if chosen != "abc111" {
		t.Fatalf("chosen = %q, want abc111", chosen)
	}
}

func TestShouldOmitEmptyModelCellWhenOtherRowsHaveModels(t *testing.T) {
	comp, _ := settingsPicker(t)
	h := rentest.Render(t, comp, rentest.Size{Width: 140, Height: 16})
	defer h.Close()
	var bare string
	for _, line := range strings.Split(h.Text(), "\n") {
		if strings.Contains(line, "resume me") {
			bare = line
		}
	}
	if bare == "" {
		t.Fatal("screen missing the row without a saved model")
	}
	if strings.Contains(bare, "acme/fast") {
		t.Fatalf("row = %q, want the model column omitted", bare)
	}
	if strings.Contains(bare, "     ·") || strings.Contains(bare, "·     ·") {
		t.Fatalf("row = %q, want no blank model cell", bare)
	}
}
