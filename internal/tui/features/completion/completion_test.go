package completion

import (
	"testing"

	"github.com/bluespada/ranch"

	"github.com/bluespada/ox/internal/tui/state"
)

func TestShouldRenderNothingWhenMenuEmpty(t *testing.T) {
	store := state.New(state.State{})
	c := &Component{Store: store}
	if got := c.Render(); got != nil {
		t.Fatalf("Render = %#v, want nil when the menu is closed", got)
	}
}

func TestShouldRenderItemsWhenMenuOpen(t *testing.T) {
	store := state.New(state.State{Menu: state.Menu{
		Items: []state.Completion{
			{Value: "help", Label: "help", Description: "Show keys\nsecond line"},
			{Value: "model", Label: "model"},
		},
	}})
	c := &Component{Store: store}
	if got := c.Render(); got == nil {
		t.Fatal("Render = nil, want the menu rows")
	}
}

func TestShouldMoveSelectionWhenArrowPressedWithMenuOpen(t *testing.T) {
	store := state.New(state.State{Menu: state.Menu{
		Items: []state.Completion{{Value: "a", Label: "a"}, {Value: "b", Label: "b"}},
	}})
	c := &Component{Store: store}
	if !c.OnKey(ranch.Key{Code: ranch.KeyDown}) {
		t.Fatal("OnKey returned false for down, want handled")
	}
	if got := store.Get().Menu.Selected; got != 1 {
		t.Fatalf("selected = %d, want 1", got)
	}
	if !c.OnKey(ranch.Key{Code: ranch.KeyUp}) {
		t.Fatal("OnKey returned false for up, want handled")
	}
	if got := store.Get().Menu.Selected; got != 0 {
		t.Fatalf("selected = %d, want 0", got)
	}
}

func TestShouldIgnoreArrowWhenMenuClosed(t *testing.T) {
	store := state.New(state.State{})
	c := &Component{Store: store}
	if c.OnKey(ranch.Key{Code: ranch.KeyDown}) {
		t.Fatal("OnKey returned true with the menu closed, want unhandled")
	}
}
