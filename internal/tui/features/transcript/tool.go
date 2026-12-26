package transcript

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"

	"github.com/bluespada/ox/internal/tui/state"
)

// Tool draws a tool call with an animated spinner glyph while it runs, a check
// glyph when it succeeds, or an error glyph when it fails, followed by the
// tool name, arguments, and the result or error line.
type Tool struct {
	Entry   state.Entry
	Colors  uikit.Colors
	Animate bool
	// SinceMs is how long the pulse has run on the frame clock; the transcript
	// drives it from a Tick so a pending row redraws without restarting the
	// animation on every frame.
	SinceMs int
}

// Render implements ranch.Component.
func (t Tool) Render() ranch.Element {
	glyph, nameColor := t.glyph()
	header := []ranch.Span{
		{Text: t.Entry.Name, Style: ranch.TextStyle{Color: nameColor, Bold: true}},
	}
	if args := argsSummary(t.Entry.Args); args != "" {
		argsColor := t.Colors.Muted
		switch {
		case t.Entry.Error != "":
			argsColor = t.Colors.Danger
		case t.Entry.Cancelled:
			argsColor = t.Colors.Warning
		}
		header = append(header, ranch.Span{Text: "(" + args + ")", Style: ranch.TextStyle{Color: argsColor}})
	}
	status, statusColor := "", t.Colors.Muted
	switch {
	case t.Entry.Pending:
	case t.Entry.Cancelled:
		status, statusColor = "cancelled", t.Colors.Warning
	case t.Entry.Error != "":
		status, statusColor = shorten(t.Entry.Error), t.Colors.Danger
	default:
		status = shorten(t.Entry.Result)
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

// glyph returns the leading dot glyph and name color for the entry: a pulsing
// accent dot while pending, success color when done, warning when cancelled,
// and error color when failed.
func (t Tool) glyph() (ranch.Element, ranch.Color) {
	switch {
	case t.Entry.Pending && t.Animate:
		return pulseGlyph(t.Colors, t.SinceMs), t.Colors.Foreground
	case t.Entry.Pending:
		return dotGlyph(t.Colors.Muted), t.Colors.Foreground
	case t.Entry.Cancelled:
		return dotGlyph(t.Colors.Warning), t.Colors.Warning
	case t.Entry.Error != "":
		return dotGlyph(t.Colors.Danger), t.Colors.Danger
	default:
		return dotGlyph(t.Colors.Success), t.Colors.Foreground
	}
}

// dotGlyph draws the reply dot in one color.
func dotGlyph(color ranch.Color) ranch.Element {
	return ranch.Text{Style: ranch.TextStyle{Color: color}, Child: replyGlyph}
}

// pulseGlyph draws the reply dot pulsing between the accent and muted colors.
// The color is picked from SinceMs on the frame clock, so a redraw at a new
// time continues the pulse instead of restarting it from a fresh Animate.
func pulseGlyph(colors uikit.Colors, sinceMs int) ranch.Element {
	const period = 1200
	phase := sinceMs % period
	if phase < 0 {
		phase = 0
	}
	color := colors.Accent
	if phase >= period/2 {
		color = colors.Muted
	}
	return dotGlyph(color)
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
