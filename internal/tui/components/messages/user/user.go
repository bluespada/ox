// Package user renders user prompt rows.
package user

import (
	"strings"

	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"

	"github.com/bluespada/ox/internal/tui/components/sigils"
)

// Render draws a user row as plain text, one line per line the prompt was
// typed on, so the row shows exactly what the composer showed. $skill and
// @mention tokens print bold in the accent color like in the composer.
// The accent bar on the left spans every rendered line.
func Render(text string, textColor ranch.Color, colors *uikit.Colors) ranch.Element {
	lines := make([][]ranch.Span, 0, strings.Count(text, "\n")+1)
	for line := range strings.SplitSeq(text, "\n") {
		lines = append(lines, spans(line, textColor, colors.Accent))
	}
	return ranch.Box{
		Style: ranch.BoxStyle{
			Flex:    ranch.StyleFlexCol,
			Border:  ranch.BorderStyleCustom{Left: true, Vertical: '┃'},
			Color:   colors.Accent,
			Padding: ranch.Padding{Left: 1},
		},
		Children: []ranch.Element{ranch.Spans{Lines: lines, Wrap: true}},
	}
}

// spans splits one line into base runs and bold accent sigil tokens.
func spans(line string, base, accent ranch.Color) []ranch.Span {
	var out []ranch.Span
	start := 0
	for _, token := range sigils.Tokens(line) {
		if start < token.Start {
			out = append(out, ranch.Span{Text: line[start:token.Start], Style: ranch.TextStyle{Color: base}})
		}
		out = append(out, ranch.Span{
			Text:  line[token.Start:token.End],
			Style: ranch.TextStyle{Color: accent, Bold: true},
		})
		start = token.End
	}
	if start < len(line) {
		out = append(out, ranch.Span{Text: line[start:], Style: ranch.TextStyle{Color: base}})
	}
	return out
}
