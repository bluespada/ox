// Package sessions renders the /resume picker: a tab bar choosing the scope
// and the stored sessions as single rows of title, model, effort, and age.
package sessions

import (
	"strings"

	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"
	"github.com/bluespada/ranch-ui-kit/components"

	"github.com/bluespada/ox/internal/protocol"
	tuistate "github.com/bluespada/ox/internal/tui/state"
)

// maxRows bounds the visible rows; the rest scroll.
const maxRows = 8

// Scope tabs.
const (
	TabThisFolder = 0
	TabAll        = 1
)

var tabLabels = []string{"This folder", "All sessions"}

// Picker renders the session picker from the shared state store. OnTab is
// called when a tab button is clicked; the app refetches the rows.
type Picker struct {
	OnTab  func(int)
	cursor *ranch.Store[int]
	offset *ranch.Store[int]
}

// New returns a picker over the shared sessions store.
func New() *Picker {
	return &Picker{cursor: ranch.NewStore(0), offset: ranch.NewStore(0)}
}

// Select moves the list cursor to row.
func (p *Picker) Select(row int) { p.cursor.Set(row) }

// Selected returns the current cursor row; it is the single selection source
// shared by the row marker and the Enter action.
func (p *Picker) Selected() int { return p.cursor.Get() }

// Move shifts the cursor by delta and clamps it to [0, count-1].
func (p *Picker) Move(delta, count int) {
	if count == 0 {
		p.cursor.Set(0)
		return
	}
	p.cursor.Set(min(max(p.cursor.Get()+delta, 0), count-1))
}

// sameSessions compares two states by tab, query, loading, error, and the row
// slice identity, so a fetch that replaces the rows redraws the picker while
// an unrelated write does not.
func sameSessions(a, b tuistate.SessionsState) bool {
	if a.Open != b.Open || a.Tab != b.Tab || a.Query != b.Query || a.Loading != b.Loading || a.Error != b.Error {
		return false
	}
	if len(a.Items) != len(b.Items) {
		return false
	}
	return len(a.Items) == 0 || &a.Items[0] == &b.Items[0]
}

// Render implements ranch.Component. The tabs sit above the list, both inset
// one column from each edge so the picker stays readable at any width.
func (p *Picker) Render() ranch.Element {
	state := ranch.UseEqual(tuistate.Sessions, func(s *tuistate.SessionsState) tuistate.SessionsState { return *s }, sameSessions)
	if !state.Open {
		return nil
	}
	colors := uikit.UseColors()
	width := max(ranch.TerminalSize().Width, 20)
	inset := max(width-2, 16)
	tabs := components.Tabs{
		Tabs:    tabItems(tabLabels),
		Active:  state.Tab,
		Variant: components.TabVariantBoxed,
		Style:   colors.StreamStyle(),
		OnChange: func(index int) {
			if p.OnTab != nil {
				p.OnTab(index)
			}
		},
	}
	return ranch.Box{
		Style: ranch.BoxStyle{Flex: ranch.StyleFlexCol, Width: width, Align: ranch.AlignCenter, Gap: 1},
		Children: []ranch.Element{
			ranch.Box{
				Style:    ranch.BoxStyle{Flex: ranch.StyleFlexCol, Width: inset, Gap: 1},
				Children: []ranch.Element{tabs, p.body(state, &colors)},
			},
		},
	}
}

func (p *Picker) body(state tuistate.SessionsState, colors *uikit.Colors) ranch.Element {
	if len(state.Items) == 0 {
		return ranch.Text{
			Style: ranch.TextStyle{Color: colors.Muted},
			Child: emptyText(state),
		}
	}
	cursor := ranch.Use(p.cursor, func(v *int) int { return *v })
	return ranch.ListView{
		Style:        ranch.ScrollStyle{Height: min(len(state.Items), maxRows)},
		RowHeight:    1,
		Count:        len(state.Items),
		Offset:       p.offset,
		Cursor:       p.cursor,
		CenterCursor: true,
		Row: func(i int) ranch.Element {
			if i < 0 || i >= len(state.Items) {
				return nil
			}
			return row(state.Items[i], i == cursor, colors)
		},
	}
}

func tabItems(labels []string) []components.Tab {
	tabs := make([]components.Tab, len(labels))
	for i, label := range labels {
		tabs[i] = components.Tab{Label: label}
	}
	return tabs
}

func emptyText(state tuistate.SessionsState) string {
	if state.Error != "" {
		return state.Error
	}
	if state.Loading {
		return "Loading…"
	}
	if state.Tab == TabThisFolder {
		return "No sessions in this folder"
	}
	return "No sessions found"
}

// Title returns the row's label: the stored title, or the first line of the
// preview for a session without one.
func Title(item protocol.SessionSummary) string {
	if item.Title != "" {
		return item.Title
	}
	for line := item.Preview; line != ""; {
		candidate, rest, _ := strings.Cut(line, "\n")
		line = rest
		if trimmed := strings.TrimSpace(candidate); trimmed != "" {
			return strings.Join(strings.Fields(trimmed), " ")
		}
	}
	return "(untitled)"
}

func display(value string) string {
	if value == "" {
		return "—"
	}
	return value
}

// row lays one session out as a flexible row: the marker and title on the
// left, the metadata cluster on the right. The title shrinks with an ellipsis
// when the row is narrow; the metadata keeps its natural width.
func row(item protocol.SessionSummary, selected bool, colors *uikit.Colors) ranch.Element {
	marker := ranch.Box{Style: ranch.BoxStyle{Flex: ranch.StyleFlexRow, Width: 1}}
	titleStyle := ranch.TextStyle{
		Color: colors.Foreground,
		Wrap:  ranch.WrapStyle{Overflow: ranch.TextOverflowEllipsis, MaxLine: 1},
	}
	if selected {
		marker.Children = []ranch.Element{
			ranch.Text{Style: ranch.TextStyle{Color: colors.Accent, Bold: true}, Child: "›"},
		}
		titleStyle.Bold = true
	}
	metaStyle := ranch.TextStyle{Color: colors.Muted}
	if selected {
		metaStyle.Color = colors.Secondary
	}
	meta := ranch.Box{
		Style: ranch.BoxStyle{Flex: ranch.StyleFlexRow, Gap: 1, Shrink: 0},
		Children: []ranch.Element{
			ranch.Text{Style: metaStyle, Child: display(item.Model)},
			ranch.Text{Style: metaStyle, Child: "·"},
			ranch.Text{Style: metaStyle, Child: display(item.Effort)},
			ranch.Text{Style: metaStyle, Child: "·"},
			ranch.Text{Style: metaStyle, Child: item.Age},
		},
	}
	return ranch.Box{
		Style: ranch.BoxStyle{Flex: ranch.StyleFlexRow, Justify: ranch.JustifySpaceBetween, Gap: 1},
		Children: []ranch.Element{
			ranch.Box{
				Style:    ranch.BoxStyle{Flex: ranch.StyleFlexRow, Gap: 1, Grow: 1, Shrink: 1, MinWidth: 8},
				Children: []ranch.Element{marker, ranch.Text{Style: titleStyle, Child: Title(item)}},
			},
			meta,
		},
	}
}
