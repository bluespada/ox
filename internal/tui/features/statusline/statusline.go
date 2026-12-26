// Package statusline renders the footer's status lines and its shortcut
// panel. The first line carries the workspace on the left and the model and
// effort on the right. The second carries the ? shortcuts hint on the left
// and the context window, cache hit share, and cost on the right.
package statusline

import (
	"strings"

	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"

	"github.com/bluespada/ox/internal/tui/state"
)

// Component draws the status lines and lists the key bindings while the
// shortcut panel is open.
type Component struct {
	Store *state.Store
	CWD   string
	// Home abbreviates CWD with ~ when it sits under the home directory.
	Home string
}

// workspace is CWD with the home directory abbreviated to ~, like a shell
// prompt's pwd.
func (c *Component) workspace() string {
	if c.Home == "" || c.CWD == "" {
		return c.CWD
	}
	home := strings.TrimRight(c.Home, "/")
	if c.CWD == home {
		return "~"
	}
	if strings.HasPrefix(c.CWD, home+"/") {
		return "~" + strings.TrimPrefix(c.CWD, home)
	}
	return c.CWD
}

// statusView is one frame's status inputs, selected out of the store. Every
// field is comparable, so a store change that touches none of them lets ranch
// skip the frame. Usage pointers are reduced to the formatted figures in the
// selector: a *transport.Usage or *transport.Cost selection is compared with
// reflect.DeepEqual after every store change.
type statusView struct {
	model         string
	effort        string
	contextFigure string
	cacheFigure   string
	costFigure    string
}

// statusFigures reduces the status figures to the three formatted strings the
// footer shows. Formats that come out empty disappear from the row.
func statusFigures(status state.Status) (context, cache, cost string) {
	return contextFigure(status), cacheHitFigure(status), costFigure(status)
}

func selectStatus(s *state.State) statusView {
	context, cache, cost := statusFigures(s.Status)
	return statusView{
		model:         s.Status.Model,
		effort:        s.Status.Effort,
		contextFigure: context,
		cacheFigure:   cache,
		costFigure:    cost,
	}
}

// Render implements ranch.Component. The shortcut panel is its own mounted
// component, so its binding loop and column layout run only while the panel is
// open or its width changes, never on a steady footer frame.
func (c *Component) Render() ranch.Element {
	view := ranch.Use(c.Store, selectStatus)
	open := ranch.Use(c.Store, func(s *state.State) bool { return s.Shortcuts })
	colors := uikit.UseColors()
	width := ranch.TerminalSize().Width

	children := make([]ranch.Element, 0, 3)
	if open {
		children = append(children, ranch.Mount(&shortcutsPanel{Width: width}))
	}
	children = append(children,
		line(text(c.workspace(), colors.Muted, false), model(view, colors), width),
		line(hint(colors, open), figures(view, colors), width),
	)
	return ranch.Box{Style: ranch.BoxStyle{Flex: ranch.StyleFlexCol}, Children: children}
}

// shortcutsPanel draws the open shortcut help. It caches the laid-out panel
// per width, so the binding loop runs once per width the footer is drawn at.
type shortcutsPanel struct {
	Width int

	at    int
	cache ranch.Element
}

// Render implements ranch.Component.
func (p *shortcutsPanel) Render() ranch.Element {
	if p.cache == nil || p.at != p.Width {
		p.at = p.Width
		p.cache = shortcuts(uikit.UseColors(), p.Width)
	}
	return p.cache
}

// line places left at the start and right at the end of one row.
func line(left, right ranch.Element, width int) ranch.Element {
	return ranch.Box{
		Style: ranch.BoxStyle{
			Flex:    ranch.StyleFlexRow,
			Width:   width,
			Justify: ranch.JustifySpaceBetween,
		},
		Children: []ranch.Element{left, right},
	}
}

func model(view statusView, colors uikit.Colors) ranch.Element {
	parts := make([]ranch.Element, 0, 2)
	if view.model != "" {
		parts = append(parts, text(view.model, colors.Foreground, false))
	}
	if view.effort != "" {
		parts = append(parts, text(view.effort, colors.Muted, false))
	}
	return cluster(parts, colors)
}

// hint draws the "? shortcuts" prompt while the panel is closed; the open
// panel owns the screen, so the prompt hides to leave only the figures.
func hint(colors uikit.Colors, open bool) ranch.Element {
	if open {
		return ranch.Box{}
	}
	return ranch.Box{
		Style: ranch.BoxStyle{Flex: ranch.StyleFlexRow, Gap: 1},
		Children: []ranch.Element{
			text("?", colors.Foreground, true),
			text("shortcuts", colors.Muted, false),
		},
	}
}

func figures(view statusView, colors uikit.Colors) ranch.Element {
	values := []string{view.contextFigure, view.cacheFigure, view.costFigure}
	parts := make([]ranch.Element, 0, len(values))
	for _, value := range values {
		if value != "" {
			parts = append(parts, text(value, colors.Muted, false))
		}
	}
	if len(parts) == 0 {
		return ranch.Box{}
	}
	return cluster(parts, colors)
}

// cluster joins parts with a muted middot separator; no parts draws an empty
// box, so a row's hidden side still leaves nothing to paint.
func cluster(parts []ranch.Element, colors uikit.Colors) ranch.Element {
	if len(parts) == 0 {
		return ranch.Box{}
	}
	joined := make([]ranch.Element, 0, len(parts)*2-1)
	for i, part := range parts {
		if i > 0 {
			joined = append(joined, text(separator, colors.Muted, false))
		}
		joined = append(joined, part)
	}
	return ranch.Box{
		Style:    ranch.BoxStyle{Flex: ranch.StyleFlexRow, Gap: 1},
		Children: joined,
	}
}

const separator = "·"

func text(s string, color ranch.Color, bold bool) ranch.Element {
	return ranch.Text{Style: ranch.TextStyle{Color: color, Bold: bold}, Child: s}
}

// Binding is one key and the action it runs.
type Binding struct {
	Key    string
	Action string
}

// Bindings lists every key the screen accepts, in the order the help panel
// draws them.
var Bindings = []Binding{
	{"enter", "send the prompt, or run the selected command"},
	{"shift+enter", "insert a newline"},
	{"tab", "accept the completion menu selection"},
	{"↑ ↓", "move through the completion menu"},
	{"ctrl+o", "expand or collapse tool output"},
	{"/", "commands"},
	{"@", "mention workspace files"},
	{"$", "invoke a skill"},
	{"?", "show this shortcut help"},
	{"ctrl+v", "paste from the clipboard"},
	{"ctrl+down", "flush the queued messages into the draft"},
	{"esc", "close a menu, clear the search, or cancel the turn"},
	{"ctrl+c", "clear the draft, cancel the turn, or quit"},
}

// shortcut layout: a column needs enough room for the key column plus a
// readable action, and two columns sit apart by the gap.
const (
	shortcutsMinColumn = 30
	shortcutsColumnGap = 2
	shortcutsKeyGap    = 2
	shortcutsPanelPad  = 2
)

// shortcutColumns reports how many columns the bindings panel lays out at
// width: two when both columns fit beside each other, one otherwise.
func shortcutColumns(width int) int {
	if width <= 0 {
		return 2
	}
	inner := width - shortcutsPanelPad
	if inner >= 2*shortcutsMinColumn+shortcutsColumnGap {
		return 2
	}
	return 1
}

// shortcuts draws the panel like an editor's which-key popup: the bindings
// split top-to-bottom into columns, each key padded to the key column and its
// action clipped with an ellipsis to the column width.
func shortcuts(colors uikit.Colors, width int) ranch.Element {
	keyWidth := 0
	for _, binding := range Bindings {
		keyWidth = max(keyWidth, ranch.StringWidth(binding.Key))
	}
	columns := shortcutColumns(width)
	perColumn := (len(Bindings) + columns - 1) / columns
	inner := width - shortcutsPanelPad
	columnWidth := 0
	if width > 0 {
		if columns == 2 {
			columnWidth = max((inner-shortcutsColumnGap)/2, 0)
		} else {
			columnWidth = max(inner, 0)
		}
	}
	cols := make([]ranch.Element, 0, columns)
	for c := 0; c < columns; c++ {
		start := c * perColumn
		end := min(start+perColumn, len(Bindings))
		if start >= end {
			break
		}
		lines := make([][]ranch.Span, 0, end-start)
		for _, binding := range Bindings[start:end] {
			action := binding.Action
			if columnWidth > 0 {
				action = clip(action, max(columnWidth-keyWidth-shortcutsKeyGap, 0))
			}
			lines = append(lines, []ranch.Span{
				{Text: pad(binding.Key, keyWidth), Style: ranch.TextStyle{Color: colors.Foreground}},
				{Text: strings.Repeat(" ", shortcutsKeyGap), Style: ranch.TextStyle{Color: colors.Muted}},
				{Text: action, Style: ranch.TextStyle{Color: colors.Muted}},
			})
		}
		style := ranch.BoxStyle{Flex: ranch.StyleFlexCol}
		if columnWidth > 0 {
			style.Width = columnWidth
		}
		cols = append(cols, ranch.Box{Style: style, Children: []ranch.Element{ranch.Spans{Lines: lines}}})
	}
	return ranch.Box{
		Style: ranch.BoxStyle{
			Flex:    ranch.StyleFlexRow,
			Gap:     shortcutsColumnGap,
			Padding: ranch.Padding{Left: 1, Right: 1},
			Margin:  ranch.Padding{Bottom: 1},
		},
		Children: cols,
	}
}

func pad(s string, width int) string {
	if n := width - ranch.StringWidth(s); n > 0 {
		return s + strings.Repeat(" ", n)
	}
	return s
}

// clip shortens text to width cells, marking the cut with an ellipsis.
func clip(text string, width int) string {
	if width <= 0 {
		return ""
	}
	if ranch.StringWidth(text) <= width {
		return text
	}
	runes := []rune(text)
	for len(runes) > 0 && ranch.StringWidth(string(runes))+1 > width {
		runes = runes[:len(runes)-1]
	}
	return string(runes) + "…"
}

// contextFigure formats the context window as used/max (percent), such as
// "239.3K/1M (23%)". Before any response reports usage the used side shows
// "--", as in "--/1M". It is empty until the model reports a window.
func contextFigure(status state.Status) string {
	if status.ContextWindow <= 0 {
		return ""
	}
	size := tokensLabel(status.ContextWindow)
	if status.ContextUsed <= 0 {
		return "--/" + size
	}
	share := float64(status.ContextUsed) / float64(status.ContextWindow)
	return tokensLabel(status.ContextUsed) + "/" + size + " (" + percentLabel(share) + ")"
}

// cacheHitFigure formats the newest request's cache hit share as "CH 99%".
// It hides until one request reported a prompt the cache could serve.
func cacheHitFigure(status state.Status) string {
	usage := status.LastUsage
	if usage == nil {
		return ""
	}
	prompt := usage.Input + usage.CacheRead + usage.CacheWrite
	if prompt == 0 {
		return ""
	}
	return "CH " + percentLabel(float64(usage.CacheRead)/float64(prompt))
}
