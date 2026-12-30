// Package sessions renders the /resume picker: a tab bar choosing the scope
// and the stored sessions as single rows of title and metadata.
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

var tabLabels = []string{"This folder", "All workspaces"}

// Picker renders the session picker from the shared state store. OnTab is
// called when a tab button is clicked; the app refilters the cached rows.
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
				Children: []ranch.Element{tabs, p.body(state, &colors, inset)},
			},
		},
	}
}

func (p *Picker) body(state tuistate.SessionsState, colors *uikit.Colors, inner int) ranch.Element {
	if len(state.Items) == 0 {
		return ranch.Text{
			Style: ranch.TextStyle{Color: colors.Muted},
			Child: emptyText(state),
		}
	}
	cursor := ranch.Use(p.cursor, func(v *int) int { return *v })
	// cwd only tells rows apart across workspaces; inside one workspace every
	// row shares it.
	showCWD := state.Tab == TabAll
	budget := max(inner-markerWidth-gapWidth-minTitle, 0)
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
			return row(state.Items[i], i == cursor, colors, showCWD, budget)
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

const (
	// markerWidth leaves room for the selection marker and its gap before the
	// title.
	markerWidth = 2
	// gapWidth is the gap between the title and the metadata cluster.
	gapWidth = 1
	// minTitle is the narrowest title column worth showing; below it the
	// metadata drops instead.
	minTitle = 16

	maxCWDWidth    = 24
	maxModelWidth  = 28
	maxEffortWidth = 8
	sepWidth       = 3 // " · "
)

// metaColumns is the metadata shown on a row after dropping what no longer
// fits the available width. The drop order is effort first, then model, then
// cwd shrunk to its basename and finally dropped; age stays longest because
// it is the smallest column and the tiebreaker between equal titles.
type metaColumns struct {
	cwd    string
	model  string
	effort string
	age    string
}

func pickColumns(item protocol.SessionSummary, showCWD bool, budget int) []string {
	age := item.Age
	effort := display(item.Effort)
	model := display(item.Model)
	cwd := ""
	if showCWD && item.CWD != "" {
		cwd = clipLeft(shortPath(item.CWD), maxCWDWidth)
	}
	effort = clip(effort, maxEffortWidth)
	model = clip(model, maxModelWidth)
	age = clip(age, 8)
	candidates := [][]string{
		joinColumns(cwd, model, effort, age),
		joinColumns(cwd, model, "", age),
		joinColumns(cwd, "", "", age),
		joinColumns("", "", "", age),
		joinColumns("", "", "", ""),
	}
	for _, parts := range candidates {
		if metaWidth(parts) <= budget {
			return parts
		}
	}
	return nil
}

func joinColumns(cwd, model, effort, age string) []string {
	parts := make([]string, 0, 4)
	for _, part := range []string{cwd, model, effort, age} {
		if part != "" {
			parts = append(parts, part)
		}
	}
	return parts
}

func metaWidth(parts []string) int {
	if len(parts) == 0 {
		return 0
	}
	width := sepWidth * (len(parts) - 1)
	for _, part := range parts {
		width += ranch.StringWidth(part)
	}
	return width
}

// clip cuts value to width columns, ending with an ellipsis when it had to.
func clip(value string, width int) string {
	if ranch.StringWidth(value) <= width {
		return value
	}
	if width <= 1 {
		return "…"
	}
	runes := []rune(value)
	out := make([]rune, 0, len(runes))
	used := 0
	for _, r := range runes {
		w := ranch.StringWidth(string(r))
		if used+w > width-1 {
			break
		}
		out = append(out, r)
		used += w
	}
	return string(out) + "…"
}

// clipLeft cuts a path from the head so the identifying tail survives:
// /home/me/projects/ox becomes …/projects/ox.
func clipLeft(path string, width int) string {
	if ranch.StringWidth(path) <= width {
		return path
	}
	if width <= 1 {
		return "…"
	}
	runes := []rune(path)
	used := 1 // the ellipsis
	start := len(runes)
	for start > 0 {
		w := ranch.StringWidth(string(runes[start-1]))
		if used+w > width {
			break
		}
		used += w
		start--
	}
	return "…" + string(runes[start:])
}

// shortPath cuts a path to a few trailing segments with a leading ellipsis:
// /home/me/Workspaces/ox becomes `…/Workspaces/ox`.
const shortPathSegments = 2

func shortPath(path string) string {
	parts := strings.Split(strings.TrimSuffix(path, "/"), "/")
	// A leading empty segment is the root slash and does not count.
	drop := len(parts) - shortPathSegments
	if parts[0] == "" {
		drop--
	}
	if drop <= 0 {
		return path
	}
	return "…/" + strings.Join(parts[len(parts)-shortPathSegments:], "/")
}

// row lays one session out as a flexible row: the marker and title on the
// left, the metadata cluster on the right. The title shrinks with an ellipsis
// when the row is narrow; the metadata keeps its natural width.
func row(item protocol.SessionSummary, selected bool, colors *uikit.Colors, showCWD bool, budget int) ranch.Element {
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
	children := []ranch.Element{
		marker,
		ranch.Box{
			Style:    ranch.BoxStyle{Flex: ranch.StyleFlexRow, Grow: 1, Shrink: 1, MinWidth: minTitle},
			Children: []ranch.Element{ranch.Text{Style: titleStyle, Child: Title(item)}},
		},
	}
	if parts := pickColumns(item, showCWD, budget); len(parts) > 0 {
		nodes := make([]ranch.Element, 0, len(parts)*2-1)
		for i, part := range parts {
			if i > 0 {
				nodes = append(nodes, ranch.Text{Style: metaStyle, Child: "·"})
			}
			nodes = append(nodes, ranch.Text{Style: metaStyle, Child: part})
		}
		children = append(children, ranch.Box{
			Style:    ranch.BoxStyle{Flex: ranch.StyleFlexRow, Gap: 1, Shrink: 0},
			Children: nodes,
		})
	}
	return ranch.Box{
		Style:    ranch.BoxStyle{Flex: ranch.StyleFlexRow, Justify: ranch.JustifySpaceBetween, Gap: 1},
		Children: children,
	}
}
