// Package sessions renders the /resume picker: a header with the session
// count and scope tabs, and one row per session with its workspace, age, and
// turn count in a right cluster.
package sessions

import (
	"slices"
	"strconv"
	"strings"

	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"

	"github.com/bluespada/ox/internal/tui/state"
)

const (
	// maxVisible caps the rows the list draws.
	maxVisible = 20
	// minTitleColumn is the narrowest title keeps the metadata cluster.
	minTitleColumn = 12
	// maxTitleColumn is the widest the title column grows.
	maxTitleColumn = 60
	// columnGap separates the title from the metadata cluster.
	columnGap = 4
	separator = " · "
)

// TabLabels names the picker's scopes in display order.
var TabLabels = []string{"Current workspace", "All workspaces"}

// Component draws the resume picker. Sessions reloads the rows for a tab and
// query; OnResume receives the chosen session ID.
type Component struct {
	Store    *state.Store
	Sessions func(tab int, query string) []state.SessionItem
	OnResume func(id string)
}

// Render implements ranch.Component. A nil element hides the slot when the
// picker is closed.
func (c *Component) Render() ranch.Element {
	picker := ranch.Use(c.Store, func(s *state.State) state.SessionPicker {
		return state.SessionPicker{
			Open:     s.Sessions.Open,
			Tab:      s.Sessions.Tab,
			Query:    s.Sessions.Query,
			Items:    slices.Clone(s.Sessions.Items),
			Selected: s.Sessions.Selected,
		}
	})
	if !picker.Open {
		return nil
	}
	colors := uikit.UseColors()
	width := ranch.TerminalSize().Width
	children := []ranch.Element{
		header(picker, colors),
		ranch.Spans{Lines: [][]ranch.Span{{{Text: " ", Style: ranch.TextStyle{Color: colors.Background}}}}},
		c.list(picker, colors, width),
	}
	if picker.Query != "" {
		children = append(children, ranch.Text{Style: ranch.TextStyle{Color: colors.Muted}, Child: "filter: " + picker.Query})
	}
	children = append(children, ranch.Spans{Lines: [][]ranch.Span{{
		{Text: "↑↓ navigate     tab scope     enter resume     esc close", Style: ranch.TextStyle{Color: colors.Muted}},
	}}})
	return ranch.Box{
		Style:    ranch.BoxStyle{Flex: ranch.StyleFlexCol, Margin: ranch.Padding{Top: 1}},
		Children: children,
	}
}

// header draws the session count and the scope tabs on one row, the active
// tab bracketed like fx's.
func header(picker state.SessionPicker, colors uikit.Colors) ranch.Element {
	spans := []ranch.Span{
		{Text: "Sessions " + strconv.Itoa(len(picker.Items)), Style: ranch.TextStyle{Color: colors.Foreground, Bold: true}},
	}
	for i, label := range TabLabels {
		style := ranch.TextStyle{Color: colors.Muted}
		text := label
		if i == picker.Tab {
			style.Color = colors.Accent
			style.Bold = true
			text = "[" + label + "]"
		}
		spans = append(spans,
			ranch.Span{Text: "  ", Style: style},
			ranch.Span{Text: text, Style: style},
		)
	}
	return ranch.Spans{Lines: [][]ranch.Span{spans}}
}

type columns struct {
	title     int
	workspace int
	age       int
	turns     int
}

func measureColumns(items []state.SessionItem) columns {
	cols := columns{title: minTitleColumn}
	for _, item := range items {
		cols.title = max(cols.title, ranch.StringWidth(titleText(item)))
		cols.workspace = max(cols.workspace, ranch.StringWidth(workspaceLabel(item.CWD)))
		cols.age = max(cols.age, ranch.StringWidth(item.Age))
		cols.turns = max(cols.turns, ranch.StringWidth(turnsLabel(item.Turns)))
	}
	cols.title = min(cols.title, maxTitleColumn)
	return cols
}

func titleText(item state.SessionItem) string {
	title := item.Preview
	if title == "" {
		title = item.ID
	}
	return strings.ReplaceAll(title, "\n", " ")
}

func workspaceLabel(cwd string) string {
	if cwd == "" {
		return ""
	}
	if i := strings.LastIndexByte(strings.TrimRight(cwd, "/"), '/'); i >= 0 {
		return cwd[i+1:]
	}
	return cwd
}

func turnsLabel(turns int) string {
	if turns == 1 {
		return "1 turn"
	}
	return strconv.Itoa(turns) + " turns"
}

func (c *Component) list(picker state.SessionPicker, colors uikit.Colors, width int) ranch.Element {
	if len(picker.Items) == 0 {
		return ranch.Spans{Lines: [][]ranch.Span{{
			{Text: "  No sessions found.", Style: ranch.TextStyle{Color: colors.Muted}},
		}}}
	}
	cols := measureColumns(picker.Items)
	start := 0
	if picker.Selected >= maxVisible {
		start = picker.Selected - maxVisible + 1
	}
	end := min(start+maxVisible, len(picker.Items))
	rows := make([]ranch.Element, 0, end-start+1)
	for i := start; i < end; i++ {
		rows = append(rows, row(picker.Items[i], i == picker.Selected, cols, colors, width))
	}
	if hidden := len(picker.Items) - end; hidden > 0 {
		rows = append(rows, ranch.Spans{Lines: [][]ranch.Span{{
			{Text: "  ↓ " + strconv.Itoa(hidden) + " more", Style: ranch.TextStyle{Color: colors.Muted}},
		}}})
	}
	return ranch.Box{Style: ranch.BoxStyle{Flex: ranch.StyleFlexCol}, Children: rows}
}

// row draws one session: an arrow marker and its title on the left, then the
// workspace, age, and turn count in fixed columns on the right. The selected
// row is bold and bright; the others are muted. The cluster drops when the
// title column would fall below minTitleColumn.
func row(item state.SessionItem, selected bool, cols columns, colors uikit.Colors, width int) ranch.Element {
	indent := 2
	if width > 0 && width <= 4 {
		indent = 0
	}
	cluster := cols.workspace + len(separator) + cols.age + len(separator) + cols.turns
	available := width - 1 - indent - columnGap - cluster
	showMeta := width <= 0 || available >= minTitleColumn
	titleWidth := width - indent
	if showMeta {
		titleWidth = min(cols.title, available)
		if titleWidth < minTitleColumn {
			titleWidth = minTitleColumn
		}
	}
	marker, markerColor := strings.Repeat(" ", indent), colors.Muted
	if selected {
		marker, markerColor = "→ ", colors.Accent
	}
	color := colors.Muted
	bold := false
	if selected {
		color = colors.Foreground
		bold = true
	}
	titleStyle := ranch.TextStyle{Color: color, Bold: bold}
	spans := []ranch.Span{
		{Text: marker, Style: ranch.TextStyle{Color: markerColor}},
		{Text: pad(clip(titleText(item), max(titleWidth, 0)), max(titleWidth, 0)), Style: titleStyle},
	}
	if showMeta {
		age := strings.Repeat(" ", max(0, cols.age-ranch.StringWidth(item.Age))) + item.Age
		spans = append(spans,
			ranch.Span{Text: strings.Repeat(" ", columnGap), Style: titleStyle},
			ranch.Span{Text: pad(workspaceLabel(item.CWD), cols.workspace) + separator + age + separator + turnsLabel(item.Turns), Style: titleStyle},
		)
	}
	return ranch.Spans{Lines: [][]ranch.Span{spans}}
}

func clip(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	if limit <= 1 {
		return string(runes[:max(limit, 0)])
	}
	return string(runes[:limit-1]) + "…"
}

func pad(text string, width int) string {
	if n := width - ranch.StringWidth(text); n > 0 {
		return text + strings.Repeat(" ", n)
	}
	return text
}

func (c *Component) reload(tab int, query string) {
	if c.Sessions == nil {
		return
	}
	state.SetSessions(c.Store, tab, query, c.Sessions(tab, query))
}

func (c *Component) switchTab(index int) {
	if index < 0 || index >= len(TabLabels) {
		return
	}
	c.reload(index, c.Store.Get().Sessions.Query)
}

// OnKey implements ranch.KeyHandler. It takes every key while the picker is
// open so typing filters instead of editing the draft.
func (c *Component) OnKey(key ranch.Key) bool {
	picker := c.Store.Get().Sessions
	if !picker.Open {
		return false
	}
	if key.Kind == ranch.KeyRelease {
		return true
	}
	if key.Mods == 0 {
		switch key.Code {
		case ranch.KeyUp:
			state.MoveSession(c.Store, -1)
			return true
		case ranch.KeyDown:
			state.MoveSession(c.Store, 1)
			return true
		case ranch.KeyTab:
			c.switchTab((picker.Tab + 1) % len(TabLabels))
			return true
		case ranch.KeyLeft:
			c.switchTab(max(picker.Tab-1, 0))
			return true
		case ranch.KeyRight:
			c.switchTab(min(picker.Tab+1, len(TabLabels)-1))
			return true
		case ranch.KeyEsc:
			state.CloseSessions(c.Store)
			return true
		case ranch.KeyEnter:
			items := picker.Items
			if len(items) == 0 {
				return true
			}
			selected := min(max(picker.Selected, 0), len(items)-1)
			id := items[selected].ID
			state.CloseSessions(c.Store)
			if c.OnResume != nil {
				c.OnResume(id)
			}
			return true
		case ranch.KeyBackspace:
			if picker.Query != "" {
				query := []rune(picker.Query)
				c.reload(picker.Tab, string(query[:len(query)-1]))
			}
			return true
		}
	}
	if key.Text != "" {
		c.reload(picker.Tab, picker.Query+key.Text)
		return true
	}
	return true
}
