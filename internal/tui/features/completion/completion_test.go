package completion

import (
	"testing"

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

func TestShouldMoveSelectionWhenMenuOpen(t *testing.T) {
	store := state.New(state.State{Menu: state.Menu{
		Items: []state.Completion{{Value: "a", Label: "a"}, {Value: "b", Label: "b"}},
	}})
	c := state.Composer{Store: store}
	if !c.Move(1) {
		t.Fatal("Move returned false for down, want moved")
	}
	if got := store.Get().Menu.Selected; got != 1 {
		t.Fatalf("selected = %d, want 1", got)
	}
	if !c.Move(-1) {
		t.Fatal("Move returned false for up, want moved")
	}
	if got := store.Get().Menu.Selected; got != 0 {
		t.Fatalf("selected = %d, want 0", got)
	}
}

func TestShouldIgnoreArrowWhenMenuClosed(t *testing.T) {
	c := state.Composer{Store: state.New(state.State{})}
	if c.Move(1) {
		t.Fatal("Move returned true with the menu closed, want not moved")
	}
}
