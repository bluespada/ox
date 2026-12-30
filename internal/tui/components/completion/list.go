package completion

import (
	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"
)

// maxRows bounds the visible picker rows; the rest scroll.
const maxRows = 6

// List is the picker layout shared by every completion source: a selection
// marker, the candidate name clipped with an ellipsis when it overflows, and
// its detail pushed against the right edge. The selected row stays centered
// while scrolling and only moves toward the edges at the start and end of the
// candidates.
type List struct {
	state  *ranch.Store[State]
	cursor *ranch.Store[int]
	offset *ranch.Store[int]
}

// sameItems compares two candidate slices by backing array. The menu replaces
// the slice on every write (Open, Set, Close), so an unchanged list keeps the
// same array and the picker scope stays clean while the query or selection
// changes.
func sameItems(a, b []Item) bool {
	if len(a) != len(b) {
		return false
	}
	return len(a) == 0 || &a[0] == &b[0]
}

// NewList returns a list over the shared picker state.
func NewList(state *ranch.Store[State]) *List {
	if state == nil {
		state = ranch.NewStore(State{})
	}
	return &List{
		state:  state,
		cursor: ranch.NewStore(0),
		offset: ranch.NewStore(0),
	}
}

// Select moves the list cursor to row.
func (l *List) Select(row int) {
	l.cursor.Set(row)
}

// Render implements ranch.Component.
func (l *List) Render() ranch.Element {
	items := ranch.UseEqual(l.state, func(s *State) []Item { return s.Items }, sameItems)
	if len(items) == 0 {
		return nil
	}
	colors := uikit.UseColors()
	cursor := ranch.Use(l.cursor, func(v *int) int { return *v })
	column := nameColumn(items, max(ranch.TerminalSize().Width, 1))
	list := ranch.ListView{
		Style:        ranch.ScrollStyle{Height: min(len(items), maxRows)},
		RowHeight:    1,
		Count:        len(items),
		Offset:       l.offset,
		Cursor:       l.cursor,
		CenterCursor: true,
		Row: func(i int) ranch.Element {
			if i < 0 || i >= len(items) {
				return nil
			}
			return listRow(items[i], i == cursor, &colors, column)
		},
	}
	return ranch.Box{
		Style:    ranch.BoxStyle{Flex: ranch.StyleFlexCol, Grow: 0, Shrink: 0},
		Children: []ranch.Element{list},
	}
}

// nameColumn reports the width of the name column so every detail starts on
// the same cell. The column fits the widest name, clipped so a detail still
// gets half the row; a detail too long for the rest is clipped with an
// ellipsis by its text style.
func nameColumn(items []Item, total int) int {
	names, details := 0, 0
	for _, item := range items {
		names = max(names, ranch.StringWidth(item.Value))
		if item.Detail != "" {
			details = max(details, ranch.StringWidth(item.Detail))
		}
	}
	room := max(total-2, 1)
	if details > 0 {
		detailRoom := min(details+1, max(room/2, 1))
		room = max(room-detailRoom, 1)
	}
	return min(names, room)
}

// listRow lays one candidate out with the marker column, the name clipped to
// the shared name column, and the detail after it.
func listRow(item Item, selected bool, colors *uikit.Colors, nameWidth int) ranch.Element {
	marker := ranch.Box{Style: ranch.BoxStyle{Flex: ranch.StyleFlexRow, Width: 1}}
	nameStyle := ranch.TextStyle{
		Color: colors.Foreground,
		Wrap:  ranch.WrapStyle{Overflow: ranch.TextOverflowEllipsis, MaxLine: 1},
	}
	if selected {
		marker.Children = []ranch.Element{
			ranch.Text{Style: ranch.TextStyle{Color: colors.Accent, Bold: true}, Child: "›"},
		}
		nameStyle.Bold = true
	}
	children := []ranch.Element{
		marker,
		ranch.Box{
			Style:    ranch.BoxStyle{Flex: ranch.StyleFlexRow, Width: nameWidth},
			Children: []ranch.Element{ranch.Text{Style: nameStyle, Child: item.Value}},
		},
	}
	if item.Detail != "" {
		children = append(children, ranch.Text{
			Style: ranch.TextStyle{
				Color: colors.Muted,
				Wrap:  ranch.WrapStyle{Overflow: ranch.TextOverflowEllipsis, MaxLine: 1},
			},
			Child: item.Detail,
		})
	}
	return ranch.Box{
		Style:    ranch.BoxStyle{Flex: ranch.StyleFlexRow, Gap: 1},
		Children: children,
	}
}
