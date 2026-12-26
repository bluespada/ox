// Package completion renders the suggestion menu under the composer and moves
// its selection on the arrow keys while it is open.
package completion

import (
	"slices"
	"strings"

	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"

	"github.com/bluespada/ox/internal/tui/state"
)

// maxVisible caps the rows the menu draws so a long list does not push the
// footer off the screen.
const maxVisible = 8

const columnGap = 2

// minDescWidth is the narrowest description column worth drawing; below it the
// description is dropped and the category moves next to the name.
const minDescWidth = 8

// Component draws one row per suggestion, the selected row highlighted.
type Component struct {
	Store *state.Store
}

// Render implements ranch.Component. A nil element hides the slot when the
// menu is closed. The visible window is one retained scope per row keyed by
// the suggestion's value, so a selection move rebuilds only the rows whose
// highlight changed and a steady menu builds none.
func (c *Component) Render() ranch.Element {
	menu := ranch.UseEqual(c.Store, func(s *state.State) state.Menu {
		m := s.Menu
		m.Items = slices.Clone(s.Menu.Items)
		return m
	}, menuEqual)
	if len(menu.Items) == 0 {
		return nil
	}
	return ranch.Mount(&list{Items: menu.Items, Selected: menu.Selected})
}

// visible is one row of the open menu: its suggestion and whether it carries
// the selection highlight.
type visible struct {
	item     state.Completion
	selected bool
}

// list holds the visible window of the completion menu. It measures the
// columns once per item set and draws one retained scope per visible row.
type list struct {
	Items    []state.Completion
	Selected int

	width int
	cols  columns
}

// window returns the slice of items to draw. The selection stays in the
// middle row of the window until the list runs out at either end.
func (l *list) window() (int, int) { return window(len(l.Items), l.Selected) }

// Render implements ranch.Component.
func (l *list) Render() ranch.Element {
	colors := uikit.UseColors()
	width := ranch.TerminalSize().Width
	if width != l.width {
		l.width = width
		l.cols = measureColumns(l.Items, width)
	}
	start, end := l.window()
	rows := make([]ranch.Element, 0, end-start)
	for i := start; i < end; i++ {
		v := visible{item: l.Items[i], selected: i == l.Selected}
		cols, w := l.cols, l.width
		rows = append(rows, ranch.Widget(func() ranch.Element {
			return row(v.item, v.selected, cols, colors, w)
		}))
	}
	return ranch.Box{Style: ranch.BoxStyle{Flex: ranch.StyleFlexCol}, Children: rows}
}

// window returns the slice of items to draw. The selection stays in the
// middle row of the window until the list runs out at either end.
func window(total, selected int) (int, int) {
	if total <= maxVisible {
		return 0, total
	}
	start := selected - maxVisible/2
	start = min(max(start, 0), total-maxVisible)
	return start, start + maxVisible
}

type columns struct {
	name int
	cat  int
	desc int
}

// measureColumns sizes the three columns across every item so rows line up
// while the window scrolls. The description takes whatever width is left
// after the name, category, and the gaps between them.
func measureColumns(items []state.Completion, width int) columns {
	cols := columns{}
	for _, item := range items {
		cols.name = max(cols.name, ranch.StringWidth(leftText(item)))
		cols.cat = max(cols.cat, ranch.StringWidth(item.Category))
	}
	if width <= 0 {
		return cols
	}
	rest := width - cols.name - cols.cat
	if cols.cat > 0 {
		rest -= columnGap
	}
	cols.desc = rest - columnGap
	if cols.desc < minDescWidth {
		cols.desc = 0
	}
	return cols
}

func leftText(item state.Completion) string {
	label := item.Label
	if label == "" {
		label = item.Value
	}
	return "  " + label
}

// row draws one suggestion: name on the left, the description in the middle
// with an ellipsis when it overflows, and the category on the right. The row
// is a flex row whose gaps take the spare space.
func row(item state.Completion, selected bool, cols columns, colors uikit.Colors, width int) ranch.Element {
	marker, markerColor := "  ", colors.Muted
	nameColor := colors.Muted
	bold := false
	if selected {
		marker, markerColor = "→ ", colors.Accent
		nameColor = colors.Foreground
		bold = true
	}
	label := item.Label
	if label == "" {
		label = item.Value
	}
	spans := []ranch.Span{{Text: marker, Style: ranch.TextStyle{Color: markerColor}}}
	spans = append(spans, ranch.Span{Text: label, Style: ranch.TextStyle{Color: nameColor, Bold: bold}})
	children := []ranch.Element{ranch.Box{
		Style:    ranch.BoxStyle{Width: cols.name},
		Children: []ranch.Element{ranch.Spans{Lines: [][]ranch.Span{spans}}},
	}}
	desc := firstLine(item.Description)
	if cols.desc > 0 && desc != "" {
		children = append(children, ranch.Box{
			Style: ranch.BoxStyle{Width: cols.desc},
			Children: []ranch.Element{ranch.Text{
				Child: desc,
				Style: ranch.TextStyle{
					Color: colors.Muted,
					Wrap:  ranch.WrapStyle{Overflow: ranch.TextOverflowEllipsis},
				},
			}},
		})
	}
	if item.Category != "" {
		children = append(children, ranch.Box{
			Style: ranch.BoxStyle{Width: cols.cat},
			Children: []ranch.Element{ranch.Spans{
				Style: ranch.TextStyle{Alignment: ranch.AlignmentRight},
				Lines: [][]ranch.Span{{{
					Text:  item.Category,
					Style: ranch.TextStyle{Color: colors.Muted},
				}}},
			}},
		})
	}
	style := ranch.BoxStyle{Flex: ranch.StyleFlexRow, Justify: ranch.JustifySpaceBetween}
	if width > 0 {
		style.Width = width
	}
	return ranch.Box{Style: style, Children: children}
}

// menuEqual compares two menus field by field with a slice fast path. The
// default comparison snapshots the fresh slice the selector returns and walks
// it with reflect.DeepEqual, since state.Completion is not comparable.
func menuEqual(a, b state.Menu) bool {
	return a.Kind == b.Kind && a.Start == b.Start && a.End == b.End && a.Selected == b.Selected &&
		slices.Equal(a.Items, b.Items)
}

func firstLine(text string) string {
	if line, _, ok := strings.Cut(text, "\n"); ok {
		return line
	}
	return text
}
