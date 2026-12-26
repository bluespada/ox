// Package sessions renders the /resume picker: a header with the scope tabs
// and one row per session with its workspace, age, and turn count in a right
// cluster. The composer draft filters the list, as it does in fx.
package sessions

import (
	"slices"
	"strconv"
	"strings"

	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"
	"github.com/bluespada/ranch-ui-kit/components"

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
// picker is closed. The open picker is one mounted scope, so its tab header,
// column measure, and row list are built only when the picker changes.
func (c *Component) Render() ranch.Element {
	picker := ranch.UseEqual(c.Store, func(s *state.State) state.SessionPicker {
		p := s.Sessions
		p.Items = slices.Clone(s.Sessions.Items)
		return p
	}, pickerEqual)
	if !picker.Open {
		return nil
	}
	return ranch.Mount(&pickerView{Host: c, Picker: picker})
}

// pickerView is the mounted body of the open resume picker: its header, its
// visible rows, and the key hint. Each row is a retained scope keyed by its
// session ID, so moving the selection rebuilds only the two rows that changed
// highlight and the column measure runs once per item set.
type pickerView struct {
	Host   *Component
	Picker state.SessionPicker

	cols   columns
	colsAt int
}

// header draws the picker title and the boxed scope tabs on one row.
// pickerEqual compares two pickers field by field with a slice fast path, so a
// closed picker with no rows does not walk a snapshot through reflect.
func pickerEqual(a, b state.SessionPicker) bool {
	return a.Open == b.Open && a.Tab == b.Tab && a.Selected == b.Selected && slices.Equal(a.Items, b.Items)
}

func (c *Component) header(picker state.SessionPicker, colors uikit.Colors) ranch.Element {
	style := components.DefaultTextStyle()
	style.Foreground = colors.Foreground
	style.Muted = colors.Muted
	style.Bar = colors.Accent
	style.Background = colors.Background
	tabs := make([]components.Tab, len(TabLabels))
	for i, label := range TabLabels {
		tabs[i] = components.Tab{Label: label}
	}
	return ranch.Wrap{Children: []ranch.Element{
		components.Tabs{
			Tabs:    tabs,
			Active:  picker.Tab,
			Variant: components.TabVariantBoxed,
			Style:   style,
			OnChange: func(index int) {
				switchTab(c.Store, c.Sessions, index)
			},
		},
	}}
}

type columns struct {
	title     int
	workspace int
	model     int
	age       int
	turns     int
}

// measureColumns sizes the fixed metadata columns across the visible rows in
// one pass, so no per-row work repeats in row.
func measureColumns(items []state.SessionItem) columns {
	cols := columns{title: minTitleColumn}
	for _, item := range items {
		cols.title = max(cols.title, ranch.StringWidth(titleText(item)))
		cols.workspace = max(cols.workspace, ranch.StringWidth(workspaceLabel(item.CWD)))
		cols.model = max(cols.model, ranch.StringWidth(settingsLabel(item)))
		cols.age = max(cols.age, ranch.StringWidth(item.Age))
		cols.turns = max(cols.turns, ranch.StringWidth(turnsLabel(item.Turns)))
	}
	cols.title = min(cols.title, maxTitleColumn)
	return cols
}

// settingsLabel is the session's saved model and effort, "provider/model ·
// effort", dropping the effort when the session saved none. An empty result
// hides the column for every row.
func settingsLabel(item state.SessionItem) string {
	if item.Model == "" {
		return ""
	}
	if item.Effort == "" {
		return item.Model
	}
	return item.Model + separator + item.Effort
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

// Render implements ranch.Component.
func (v *pickerView) Render() ranch.Element {
	colors := uikit.UseColors()
	width := ranch.TerminalSize().Width
	if v.colsAt != len(v.Picker.Items) {
		v.colsAt = len(v.Picker.Items)
		v.cols = measureColumns(v.Picker.Items)
	}
	children := []ranch.Element{
		v.Host.header(v.Picker, colors),
		v.list(colors, width),
		ranch.Spans{Lines: [][]ranch.Span{{
			{Text: "↑↓ navigate     tab scope     enter resume     esc close", Style: ranch.TextStyle{Color: colors.Muted}},
		}}},
	}
	return ranch.Box{
		Style:    ranch.BoxStyle{Flex: ranch.StyleFlexCol},
		Children: children,
	}
}

// list draws the visible window of sessions as retained row scopes keyed by
// session ID, then the count of rows the window hides.
func (v *pickerView) list(colors uikit.Colors, width int) ranch.Element {
	picker := v.Picker
	if len(picker.Items) == 0 {
		return ranch.Spans{Lines: [][]ranch.Span{{
			{Text: "  No sessions found.", Style: ranch.TextStyle{Color: colors.Muted}},
		}}}
	}
	cols := v.cols
	start := 0
	if picker.Selected >= maxVisible {
		start = picker.Selected - maxVisible + 1
	}
	end := min(start+maxVisible, len(picker.Items))
	visible := picker.Items[start:end]
	selectedID := ""
	if picker.Selected >= start && picker.Selected < end {
		selectedID = picker.Items[picker.Selected].ID
	}
	children := []ranch.Element{ranch.For(visible, pickerRowKey, func(item state.SessionItem) ranch.Element {
		selected := item.ID == selectedID
		return row(item, selected, cols, colors, width)
	})}
	if hidden := len(picker.Items) - end; hidden > 0 {
		children = append(children, ranch.Spans{Lines: [][]ranch.Span{{
			{Text: "  ↓ " + strconv.Itoa(hidden) + " more", Style: ranch.TextStyle{Color: colors.Muted}},
		}}})
	}
	return ranch.Box{Style: ranch.BoxStyle{Flex: ranch.StyleFlexCol}, Children: children}
}

// pickerRowKey keys one row by its session ID, so reordering the list keeps
// every row's scope.
func pickerRowKey(item state.SessionItem) string { return item.ID }

// row draws one session: an arrow marker and its title on the left, then the
// workspace, age, and turn count in fixed columns on the right. The selected
// row is bold and bright; the others are muted. The cluster drops when the
// title column would fall below minTitleColumn.
func row(item state.SessionItem, selected bool, cols columns, colors uikit.Colors, width int) ranch.Element {
	indent := 2
	if width > 0 && width <= 4 {
		indent = 0
	}
	// A row shows the model column only when it has a saved model of its
	// own; sizing it from the widest row keeps the other cells aligned.
	hasModel := settingsLabel(item) != ""
	modelWidth := 0
	if cols.model > 0 && hasModel {
		modelWidth = cols.model + len(separator)
	}
	cluster := cols.workspace + len(separator) + modelWidth + cols.age + len(separator) + cols.turns
	available := width - 1 - indent - columnGap - cluster
	showMeta := width <= 0 || available >= minTitleColumn
	showModel := showMeta && hasModel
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
		meta := pad(workspaceLabel(item.CWD), cols.workspace) + separator
		if showModel {
			meta += pad(settingsLabel(item), cols.model) + separator
		}
		meta += age + separator + turnsLabel(item.Turns)
		spans = append(spans,
			ranch.Span{Text: strings.Repeat(" ", columnGap), Style: titleStyle},
			ranch.Span{Text: meta, Style: titleStyle},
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

// Reload replaces the picker's rows for the composer draft. It is a side
// effect, so call it from a key or change handler, never from Render.
func Reload(s *state.Store, load func(tab int, query string) []state.SessionItem) {
	if load == nil {
		return
	}
	picker := s.Get().Sessions
	if !picker.Open {
		return
	}
	state.SessionQuery(s, load(picker.Tab, s.Get().Draft))
}

// switchTab reloads the rows for another scope, keeping the draft filter.
func switchTab(s *state.Store, load func(tab int, query string) []state.SessionItem, index int) {
	if index < 0 || index >= len(TabLabels) || load == nil {
		return
	}
	picker := s.Get().Sessions
	if !picker.Open {
		return
	}
	state.SetSessions(s, index, load(index, s.Get().Draft))
}

// HandleKey applies one key while the picker is open and reports whether it
// consumed it. A key it leaves unhandled reaches the focused composer input,
// so typing edits the draft that filters the list, as in fx.
func HandleKey(s *state.Store, load func(tab int, query string) []state.SessionItem, onResume func(id string), key ranch.Key) bool {
	picker := s.Get().Sessions
	if !picker.Open {
		return false
	}
	if key.Kind == ranch.KeyRelease {
		return true
	}
	if key.Mods != 0 {
		return false
	}
	switch key.Code {
	case ranch.KeyUp:
		state.MoveSession(s, -1)
	case ranch.KeyDown:
		state.MoveSession(s, 1)
	case ranch.KeyTab:
		switchTab(s, load, (picker.Tab+1)%len(TabLabels))
	case ranch.KeyLeft:
		switchTab(s, load, max(picker.Tab-1, 0))
	case ranch.KeyRight:
		switchTab(s, load, min(picker.Tab+1, len(TabLabels)-1))
	case ranch.KeyEsc:
		state.CloseSessions(s)
	case ranch.KeyEnter:
		if len(picker.Items) == 0 {
			return true
		}
		selected := min(max(picker.Selected, 0), len(picker.Items)-1)
		id := picker.Items[selected].ID
		state.CloseSessions(s)
		if onResume != nil {
			onResume(id)
		}
	default:
		return false
	}
	return true
}

// OnKey implements ranch.KeyHandler. It takes every key while the picker is
// open; the composer routes the keys it consumes here from its cursor handler
// so the input keeps focus, and this catches any that reach the shell.
func (c *Component) OnKey(key ranch.Key) bool {
	if !c.Store.Get().Sessions.Open {
		return false
	}
	HandleKey(c.Store, c.Sessions, c.OnResume, key)
	return true
}
