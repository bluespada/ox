package completion

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/bluespada/ranch"
	"github.com/bluespada/ranch/pkg/rentest"
)

func TestShouldRenderMenuRowsWithSelection(t *testing.T) {
	menu := NewMenu(nil)
	menu.Set([]Item{
		{Value: "/help", Detail: "show commands"},
		{Value: "/model", Detail: "switch model"},
	})
	h := rentest.Render(t, menu, rentest.Size{Width: 60, Height: 10})
	defer h.Close()

	if !h.WaitText("/help") || !h.WaitText("/model") || !h.WaitText("switch model") {
		t.Fatalf("screen = %q, want menu rows", h.Text())
	}
	if !strings.Contains(h.Text(), "› /help") {
		t.Fatalf("screen = %q, want the first row selected", h.Text())
	}
	menu.Move(1)
	if !h.WaitText("› /model") {
		t.Fatalf("screen = %q, want the second row selected", h.Text())
	}
	menu.Move(5)
	if got, ok := menu.Selected(); !ok || got.Value != "/model" {
		t.Fatalf("Selected() = %+v, %v; want /model clamped", got, ok)
	}
}

func TestShouldAlignValuesUnderTheMarkerColumn(t *testing.T) {
	menu := NewMenu(nil)
	menu.Set([]Item{
		{Value: "/new", Detail: "start a new agent"},
		{Value: "/quit", Detail: "exit ox"},
	})
	h := rentest.Render(t, menu, rentest.Size{Width: 60, Height: 6})
	defer h.Close()

	if !h.WaitText("› /new") || !h.WaitText("  /quit") {
		t.Fatalf("screen = %q, want unselected rows indented to the marker column", h.Text())
	}
}

func TestShouldAlignDetailsAfterTheWidestName(t *testing.T) {
	menu := NewMenu(nil)
	menu.Set([]Item{
		{Value: "/new", Detail: "start a new agent"},
		{Value: "/quit", Detail: "exit ox"},
	})
	h := rentest.Render(t, menu, rentest.Size{Width: 40, Height: 4})
	defer h.Close()

	if !h.WaitText("start a new agent") {
		t.Fatalf("screen = %q, want both rows", h.Text())
	}
	lines := h.Lines()
	if !strings.HasPrefix(lines[0], "› /new  start a new agent") {
		t.Fatalf("line = %q, want the name padded to the widest name", lines[0])
	}
	if !strings.HasPrefix(lines[1], "  /quit exit ox") {
		t.Fatalf("line = %q, want the detail on the shared column", lines[1])
	}
	firstIdx := strings.Index(lines[0], "start a new agent")
	secondIdx := strings.Index(lines[1], "exit ox")
	if firstIdx < 0 || secondIdx < 0 {
		t.Fatalf("detail columns missing in lines %q and %q", lines[0], lines[1])
	}
	first := utf8.RuneCountInString(lines[0][:firstIdx])
	second := utf8.RuneCountInString(lines[1][:secondIdx])
	if first != second {
		t.Fatalf("detail columns = %d and %d, want them aligned", first, second)
	}
}

func TestShouldClipLongNamesWithAnEllipsis(t *testing.T) {
	menu := NewMenu(nil)
	menu.Set([]Item{{Value: "/" + strings.Repeat("a", 30), Detail: "detail"}})
	h := rentest.Render(t, menu, rentest.Size{Width: 24, Height: 3})
	defer h.Close()

	if !h.WaitText("…") || !h.WaitText("detail") {
		t.Fatalf("screen = %q, want the clipped name and the detail", h.Text())
	}
	line := h.Lines()[0]
	if strings.Contains(line, strings.Repeat("a", 30)) {
		t.Fatalf("line = %q, want the name clipped to the row width", line)
	}
}

func TestShouldShowSixRowsAndCenterTheCursorWhileScrolling(t *testing.T) {
	items := make([]Item, 12)
	for i := range items {
		items[i] = Item{Value: fmt.Sprintf("/c%02d", i)}
	}
	menu := NewMenu(nil)
	menu.Set(items)
	h := rentest.Render(t, menu, rentest.Size{Width: 20, Height: 10})
	defer h.Close()

	if !h.WaitText("› /c00") {
		t.Fatalf("screen = %q, want the first row selected", h.Text())
	}
	if h.WaitText("/c06") {
		t.Fatalf("screen = %q, want only six rows visible", h.Text())
	}
	menu.Move(4)
	if !h.WaitFor(func() bool { return strings.HasPrefix(h.Lines()[3], "› /c04") }) {
		t.Fatalf("screen = %q, want the cursor row centered on the fourth line", h.Text())
	}
	if !strings.HasPrefix(h.Lines()[0], "  /c01") {
		t.Fatalf("screen = %q, want the window to scroll with the cursor", h.Text())
	}
	menu.Move(20)
	if !h.WaitFor(func() bool { return strings.HasPrefix(h.Lines()[5], "› /c11") }) {
		t.Fatalf("screen = %q, want the cursor at the end of the list", h.Text())
	}
	if !strings.HasPrefix(h.Lines()[0], "  /c06") {
		t.Fatalf("screen = %q, want the last six rows visible", h.Text())
	}
}

func TestShouldReuseTheListLayoutForAnySource(t *testing.T) {
	store := ranch.NewStore(State{Items: []Item{{Value: "$skill", Detail: "run a skill"}}})
	list := NewList(store)
	h := rentest.Render(t, list, rentest.Size{Width: 30, Height: 3})
	defer h.Close()

	if !h.WaitText("› $skill") || !h.WaitText("run a skill") {
		t.Fatalf("screen = %q, want the shared list layout for a skill candidate", h.Text())
	}
	store.Set(State{})
	if !h.WaitFor(func() bool { return list.Render() == nil }) {
		t.Fatalf("screen = %q, want the list empty after the store clears", h.Text())
	}
}

func TestShouldHideMenuWhenEmpty(t *testing.T) {
	menu := NewMenu(nil)
	if menu.Render() != nil {
		t.Fatal("Render() = non-nil, want nil for an empty menu")
	}
	menu.Set([]Item{{Value: "@alice"}})
	menu.Close()
	if _, ok := menu.Selected(); ok {
		t.Fatal("Selected() = ok, want closed menu")
	}
}

func TestShouldWindowMenuAroundTheSelection(t *testing.T) {
	items := make([]Item, 20)
	for i := range items {
		items[i] = Item{Value: "/" + strings.Repeat("x", i%3) + string(rune('a'+i))}
	}
	menu := NewMenu(nil)
	menu.Set(items)
	h := rentest.Render(t, menu, rentest.Size{Width: 60, Height: 12})
	defer h.Close()
	for range 15 {
		menu.Move(1)
	}
	if !h.WaitText("› " + items[15].Value) {
		t.Fatalf("screen = %q, want the selected row visible", h.Text())
	}
}

func TestShouldKeepTheNameColumnWhenADetailIsLongerThanTheRow(t *testing.T) {
	menu := NewMenu(nil)
	menu.Set([]Item{
		{Value: "$teach-me", Detail: "explain a concept"},
		{Value: "$terminal-browser", Detail: strings.Repeat("long description ", 20)},
	})
	h := rentest.Render(t, menu, rentest.Size{Width: 60, Height: 6})
	defer h.Close()

	if !h.WaitText("$teach-me") || !h.WaitText("$terminal-browser") {
		t.Fatalf("screen = %q, want both skill names intact", h.Text())
	}
}
