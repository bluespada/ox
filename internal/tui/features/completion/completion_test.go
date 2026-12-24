package completion

import (
	"strings"
	"testing"

	"github.com/bluespada/ranch/pkg/rentest"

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

func TestShouldKeepSelectionInTheMiddleRowWhileScrolling(t *testing.T) {
	cases := []struct {
		total, selected, wantStart, wantEnd int
	}{
		{total: 3, selected: 1, wantStart: 0, wantEnd: 3},
		{total: 20, selected: 0, wantStart: 0, wantEnd: 8},
		{total: 20, selected: 4, wantStart: 0, wantEnd: 8},
		{total: 20, selected: 5, wantStart: 1, wantEnd: 9},
		{total: 20, selected: 10, wantStart: 6, wantEnd: 14},
		{total: 20, selected: 19, wantStart: 12, wantEnd: 20},
	}
	for _, tc := range cases {
		start, end := window(tc.total, tc.selected)
		if start != tc.wantStart || end != tc.wantEnd {
			t.Fatalf("window(%d, %d) = %d..%d, want %d..%d", tc.total, tc.selected, start, end, tc.wantStart, tc.wantEnd)
		}
	}
}

func TestShouldRenderNameDescriptionAndCategoryInColumns(t *testing.T) {
	store := state.New(state.State{Menu: state.Menu{
		Selected: 1,
		Items: []state.Completion{
			{Value: "help", Label: "/help", Description: "show available slash commands", Category: "General"},
			{Value: "model", Label: "/model", Args: "<provider-id/model-id>", Description: "select model", Category: "Model"},
		},
	}})
	c := &Component{Store: store}
	h := rentest.Render(t, c, rentest.Size{Width: 80, Height: 4})
	defer h.Close()
	lines := h.Lines()
	var help, model string
	for _, line := range lines {
		switch {
		case strings.Contains(line, "/help"):
			help = line
		case strings.Contains(line, "→ /model"):
			model = line
		}
	}
	if help == "" || model == "" {
		t.Fatalf("screen = %q, want both rows", strings.Join(lines, "\n"))
	}
	for _, want := range []string{"/help", "show available slash commands", "General"} {
		if !strings.Contains(help, want) {
			t.Fatalf("help row = %q, want %q", help, want)
		}
	}
	for _, want := range []string{"→ /model", "select model", "Model"} {
		if !strings.Contains(model, want) {
			t.Fatalf("model row = %q, want %q", model, want)
		}
	}
	if strings.Contains(model, "<provider-id/model-id>") {
		t.Fatalf("model row = %q, want args hidden from the menu", model)
	}
	if strings.Index(help, "show available") <= strings.Index(help, "/help") {
		t.Fatalf("help row = %q, want description after the name", help)
	}
	if !strings.HasSuffix(strings.TrimRight(help, " "), "General") {
		t.Fatalf("help row = %q, want category at the right edge", help)
	}
}

func TestShouldTruncateDescriptionWithEllipsisWhenNarrow(t *testing.T) {
	store := state.New(state.State{Menu: state.Menu{
		Items: []state.Completion{
			{Value: "research", Label: "$research", Description: "a very long description that keeps going and going and going", Category: "Skill"},
		},
	}})
	c := &Component{Store: store}
	h := rentest.Render(t, c, rentest.Size{Width: 50, Height: 2})
	defer h.Close()
	line := h.Lines()[0]
	if !strings.Contains(line, "…") {
		t.Fatalf("row = %q, want the description truncated with an ellipsis", line)
	}
	if !strings.Contains(line, "Skill") {
		t.Fatalf("row = %q, want the category still drawn", line)
	}
}

func TestShouldIgnoreArrowWhenMenuClosed(t *testing.T) {
	c := state.Composer{Store: state.New(state.State{})}
	if c.Move(1) {
		t.Fatal("Move returned true with the menu closed, want not moved")
	}
}
