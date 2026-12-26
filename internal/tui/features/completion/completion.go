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
// menu is closed. Each visible row is one retained For scope keyed by the
// suggestion, and the row reads selection and palette in its own scope.
func (c *Component) Render() ranch.Element {
	menu := ranch.UseEqual(c.Store, func(s *state.State) state.Menu {
		m := s.Menu
		m.Items = slices.Clone(s.Menu.Items)
		return m
	}, menuEqual)
	if len(menu.Items) == 0 {
		return nil
	}
	start, end := window(len(menu.Items), menu.Selected)
	width := ranch.TerminalSize().Width
	cols := measureColumns(menu.Items, width)
	visible := menu.Items[start:end]
	return ranch.Box{
		Style: ranch.BoxStyle{Flex: ranch.StyleFlexCol},
		Children: []ranch.Element{ranch.For(visible, completionKey, func(item state.Completion) ranch.Element {
			return c.rowElement(item, cols, width)
		})},
	}
}

// completionKey keys a suggestion by its whole content, so a row keeps its
// scope while the window scrolls and loses it when the suggestion changes.
func completionKey(item state.Completion) string {
	return item.Value + "\x00" + item.Label + "\x00" + item.Args + "\x00" + item.Description + "\x00" + item.Category
}

// rowElement draws one suggestion. The selection and palette are read inside
// the row scope, so an unrelated store change leaves the row clean.
func (c *Component) rowElement(item state.Completion, cols columns, width int) ranch.Element {
	selected := ranch.Use(c.Store, func(s *state.State) bool {
		m := s.Menu
		return m.Selected >= 0 && m.Selected < len(m.Items) && m.Items[m.Selected] == item
	})
	return row(item, selected, cols, uikit.UseColors(), width)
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
