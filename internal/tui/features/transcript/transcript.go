// Package transcript renders the conversation transcript in the Claude Code
// shell style: one element per user prompt on a surface band, a bullet and
// streamed markdown for each assistant answer, and tool rows with their result
// under a status glyph.
package transcript

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"
	"github.com/bluespada/ranch-ui-kit/components"

	"github.com/bluespada/ox/internal/tui/state"
)

const (
	// streamSpeed and streamWindow pace the fade on the newest runes of a
	// streaming answer: about 130ms from arrival to settled.
	streamSpeed  = 180
	streamWindow = 24
	// fallbackChrome is the shell height below the transcript used when the
	// shell does not report it, so a standalone render still bounds the view.
	fallbackChrome = 6

	// Tool rows keep their arguments on one short line and show at most a few
	// result lines, so a large code call or listing does not bury the reply.
	maxArgRunes    = 64
	maxResultLines = 4
	maxResultRunes = 160

	promptGlyph = "❯"
	replyGlyph  = "●"
	emptyText   = "Type a prompt and press Enter."
)

// Component draws every transcript entry inside a scroll view that follows the
// end while an answer streams.
type Component struct {
	Store *state.Store
	// Chrome reports the rows the shell draws outside the transcript on the
	// current frame. Nil uses fallbackChrome.
	Chrome func() int

	offset  *ranch.Store[int]
	scroll  scroller
	streams map[int]streamTrack
}

// streamTrack remembers the text last seen for an entry and when it arrived,
// so the newest runes animate for a short time after each delta.
type streamTrack struct {
	text string
	at   time.Time
}

func (c *Component) ensure() {
	if c.offset == nil {
		c.offset = ranch.NewStore(0)
		c.scroll = scroller{offset: c.offset, pinned: true}
	}
	if c.streams == nil {
		c.streams = map[int]streamTrack{}
	}
}

// Render implements ranch.Component.
func (c *Component) Render() ranch.Element {
	c.ensure()
	entries := ranch.UseEqual(c.Store, func(s *state.State) []state.Entry { return slices.Clone(s.Entries) }, slices.Equal)
	inline := ranch.Use(c.Store, func(s *state.State) bool { return s.Inline })
	colors := uikit.UseColors()
	size := ranch.TerminalSize()
	width := max(size.Width-2, 1)

	// Track when each streaming answer last changed and whether any is still
	// pending. A Tick drives frames while one streams so the newest runes
	// settle instead of jumping in with the next delta.
	streaming := false
	since := make(map[int]int)
	for i, entry := range entries {
		if entry.Role != state.RoleAssistant || !entry.Pending || entry.Text == "" {
			continue
		}
		streaming = true
		since[i] = c.touch(i, entry.Text)
	}
	for index := range c.streams {
		if index >= len(entries) {
			delete(c.streams, index)
		}
	}

	build := func(tMs int) ranch.Element {
		rows := make([]ranch.Element, 0, len(entries)+1)
		if len(entries) == 0 {
			rows = append(rows, welcome(colors))
		}
		for i, entry := range entries {
			if pendingPlaceholder(entry) {
				continue
			}
			rows = append(rows, c.row(i, entry, colors, width, since[i]+tMs))
		}
		return ranch.Box{Style: ranch.BoxStyle{Flex: ranch.StyleFlexCol, Gap: 1}, Children: rows}
	}

	var content ranch.Element
	if streaming {
		content = &components.Tick{Start: time.Now(), Build: build}
	} else {
		content = build(0)
	}
	if inline {
		// Inline drawing leaves scrolling to the terminal scrollback: the
		// transcript prints its full height with no internal scroll view.
		return content
	}
	contentHeight := content.Measure(ranch.Constraints{MaxWidth: size.Width}).Height
	chrome := fallbackChrome
	if c.Chrome != nil {
		chrome = c.Chrome()
	}
	viewport := max(size.Height-chrome, 1)
	c.scroll.follow(contentHeight, viewport)
	return ranch.Box{
		Style: ranch.BoxStyle{Flex: ranch.StyleFlexCol, Grow: 1, Shrink: 1},
		Children: []ranch.Element{
			ranch.ScrollView{Offset: c.offset, Child: content},
		},
	}
}

// pendingPlaceholder reports an assistant entry that has no content yet; the
// loading indicator shows its state instead.
func pendingPlaceholder(entry state.Entry) bool {
	return entry.Role == state.RoleAssistant && entry.Pending && entry.Text == "" && entry.Error == ""
}

// row builds the element for one entry: each message is its own element.
func (c *Component) row(index int, entry state.Entry, colors uikit.Colors, width, sinceMs int) ranch.Element {
	switch entry.Role {
	case state.RoleUser:
		return userRow(colors, entry.Text)
	case state.RoleAssistant:
		return assistantRow(entry, colors, width, sinceMs)
	case state.RoleTool:
		return toolRow(colors, entry)
	default:
		return infoRow(colors, entry.Text)
	}
}

// welcome is the startup block shown before the first prompt.
func welcome(colors uikit.Colors) ranch.Element {
	title := []ranch.Span{
		{Text: replyGlyph + " ", Style: ranch.TextStyle{Color: colors.Accent}},
		{Text: "ox", Style: ranch.TextStyle{Color: colors.Foreground, Bold: true}},
	}
	return ranch.Box{
		Style: ranch.BoxStyle{Flex: ranch.StyleFlexCol},
		Children: []ranch.Element{
			ranch.Spans{Lines: [][]ranch.Span{title}},
			ranch.Box{
				Style:    ranch.BoxStyle{Padding: ranch.Padding{Left: 2}},
				Children: []ranch.Element{ranch.Text{Style: ranch.TextStyle{Color: colors.Muted}, Child: emptyText}},
			},
		},
	}
}

// userRow draws one user prompt with the muted prompt glyph. The prompt is
// drawn on the terminal background with no fill.
func userRow(colors uikit.Colors, prompt string) ranch.Element {
	return ranch.Box{
		Style: ranch.BoxStyle{Flex: ranch.StyleFlexRow, Gap: 1},
		Children: []ranch.Element{
			ranch.Text{
				Style: ranch.TextStyle{Color: colors.Muted},
				Child: promptGlyph,
			},
			ranch.Box{
				Style: ranch.BoxStyle{
					Flex:   ranch.StyleFlexRow,
					Grow:   1,
					Shrink: 1,
				},
				Children: []ranch.Element{
					ranch.Text{
						Style: ranch.TextStyle{Color: colors.Foreground},
						Child: prompt,
					},
				},
			},
		},
	}
}

// assistantRow draws the reply bullet and the markdown answer. A streaming
// answer renders through Markdown.Live so only the newest runes animate.
func assistantRow(entry state.Entry, colors uikit.Colors, width, sinceMs int) ranch.Element {
	contentWidth := max(width-2, 1)
	var body ranch.Element
	switch {
	case entry.Error != "":
		body = ranch.Text{Style: ranch.TextStyle{Color: colors.Danger}, Child: entry.Error}
	case entry.Pending:
		md := components.Markdown{
			Content: entry.Text,
			Style:   colors.MarkdownStyle(),
			Effect:  components.Opacity,
			Window:  streamWindow,
		}
		body = md.Live(contentWidth, sinceMs, streamSpeed)
	default:
		md := components.Markdown{
			Content: entry.Text,
			Style:   colors.MarkdownStyle(),
			Effect:  components.Opacity,
		}
		body = md.Static(contentWidth)
	}
	return ranch.Box{
		Style: ranch.BoxStyle{Flex: ranch.StyleFlexRow, Gap: 1},
		Children: []ranch.Element{
			ranch.Text{Style: ranch.TextStyle{Color: colors.Foreground}, Child: replyGlyph},
			ranch.Box{
				Style:    ranch.BoxStyle{Flex: ranch.StyleFlexCol, Grow: 1, Shrink: 1},
				Children: []ranch.Element{body},
			},
		},
	}
}

// touch records the text last seen for entry index and returns the
// milliseconds since it changed.
func (c *Component) touch(index int, text string) int {
	track, ok := c.streams[index]
	if !ok || track.text != text {
		track = streamTrack{text: text, at: time.Now()}
		c.streams[index] = track
	}
	return int(time.Since(track.at).Milliseconds())
}

// toolRow draws a tool call with an animated spinner glyph while it runs, a
// check glyph when it succeeds, or an error glyph when it fails, followed by
// the tool name, arguments, and the result or error line.
func toolRow(colors uikit.Colors, entry state.Entry) ranch.Element {
	glyph, nameColor := toolGlyph(colors, entry)
	header := []ranch.Span{
		{Text: entry.Name, Style: ranch.TextStyle{Color: nameColor, Bold: true}},
	}
	if args := argsSummary(entry.Args); args != "" {
		argsColor := colors.Muted
		switch {
		case entry.Error != "":
			argsColor = colors.Danger
		case entry.Cancelled:
			argsColor = colors.Warning
		}
		header = append(header, ranch.Span{Text: "(" + args + ")", Style: ranch.TextStyle{Color: argsColor}})
	}
	status, statusColor := "", colors.Muted
	switch {
	case entry.Pending:
	case entry.Cancelled:
		status, statusColor = "cancelled", colors.Warning
	case entry.Error != "":
		status, statusColor = shorten(entry.Error), colors.Danger
	default:
		status = shorten(entry.Result)
	}
	children := []ranch.Element{
		ranch.Box{
			Style: ranch.BoxStyle{Flex: ranch.StyleFlexRow, Gap: 1},
			Children: []ranch.Element{
				glyph,
				ranch.Spans{Lines: [][]ranch.Span{header}},
			},
		},
	}
	if status != "" {
		children = append(children, ranch.Box{
			Style:    ranch.BoxStyle{Flex: ranch.StyleFlexRow, Padding: ranch.Padding{Left: 2}},
			Children: []ranch.Element{ranch.Text{Style: ranch.TextStyle{Color: statusColor}, Child: "⎿  " + status}},
		})
	}
	return ranch.Box{Style: ranch.BoxStyle{Flex: ranch.StyleFlexCol}, Children: children}
}

// toolGlyph returns the leading dot glyph and name color for a tool entry: a
// pulsing accent dot while pending, success color when done, warning when
// cancelled, and error color when failed.
func toolGlyph(colors uikit.Colors, entry state.Entry) (ranch.Element, ranch.Color) {
	switch {
	case entry.Pending:
		return pulseGlyph(colors), colors.Foreground
	case entry.Cancelled:
		return dotGlyph(colors.Warning), colors.Warning
	case entry.Error != "":
		return dotGlyph(colors.Danger), colors.Danger
	default:
		return dotGlyph(colors.Success), colors.Foreground
	}
}

// dotGlyph draws the reply dot in one color.
func dotGlyph(color ranch.Color) ranch.Element {
	return ranch.Text{Style: ranch.TextStyle{Color: color}, Child: replyGlyph}
}

// pulseGlyph draws the reply dot pulsing between the accent and muted colors
// on the frame clock while a tool runs.
func pulseGlyph(colors uikit.Colors) ranch.Element {
	return ranch.Animate{
		Children: []ranch.Element{
			dotGlyph(colors.Accent),
			dotGlyph(colors.Muted),
		},
		DurationMs: 1200,
		Transition: ranch.TransitionTween,
		Ease:       ranch.EaseLinear,
	}
}

// argsSummary renders tool arguments on one short line. JSON arguments with a
// command, query, or path field show that field; JSON with only code and a
// status (a codemode call whose status goes to the loading indicator) shows
// nothing; anything else is flattened to one line and truncated.
func argsSummary(args string) string {
	if args == "" {
		return ""
	}
	var fields struct {
		Code    string `json:"code"`
		Command string `json:"command"`
		Query   string `json:"query"`
		Path    string `json:"path"`
		Status  string `json:"status"`
	}
	if json.Unmarshal([]byte(args), &fields) == nil {
		if fields.Code != "" || fields.Status != "" {
			for _, candidate := range []string{fields.Command, fields.Query, fields.Path} {
				if candidate != "" {
					return truncate(candidate, maxArgRunes)
				}
			}
			return ""
		}
		for _, candidate := range []string{fields.Command, fields.Query, fields.Path} {
			if candidate != "" {
				return truncate(candidate, maxArgRunes)
			}
		}
	}
	return truncate(strings.Join(strings.Fields(args), " "), maxArgRunes)
}

// shorten limits a tool result or error to a few short lines and reports how
// many lines were hidden.
func shorten(text string) string {
	if text == "" {
		return ""
	}
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	hidden := 0
	if len(lines) > maxResultLines {
		hidden = len(lines) - maxResultLines
		lines = lines[:maxResultLines]
	}
	for i, line := range lines {
		lines[i] = truncate(line, maxResultRunes)
	}
	if hidden > 0 {
		lines = append(lines, fmt.Sprintf("… +%d lines", hidden))
	}
	return strings.Join(lines, "\n")
}

func truncate(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit-1]) + "…"
}

// infoRow draws a muted system note, such as a slash command reply.
func infoRow(colors uikit.Colors, note string) ranch.Element {
	return ranch.Box{
		Style:    ranch.BoxStyle{Padding: ranch.Padding{Left: 2}},
		Children: []ranch.Element{ranch.Text{Style: ranch.TextStyle{Color: colors.Muted}, Child: note}},
	}
}
