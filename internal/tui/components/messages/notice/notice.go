// Package notice renders notice rows: abort, warning, and status lines.
package notice

import (
	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"
	"github.com/bluespada/ranch-ui-kit/components"

	"github.com/bluespada/ox/internal/tui/components/messages/style"
)

// Kind selects the tone color of a notice row.
type Kind uint8

const (
	// Info is a neutral status line shown dim.
	Info Kind = iota
	// Warn is a caution shown in the warning color.
	Warn
	// Error is a failure shown in the danger color.
	Error
)

// Render draws one notice row: the text in the tone color, behind a blank
// gutter glyph so it aligns with the other transcript rows. An empty text
// renders no row.
func Render(level Kind, text string, colors *uikit.Colors) ranch.Element {
	if text == "" {
		return nil
	}
	return components.MessageContent{
		PrefixStyle: components.PrefixPulsating,
		Prefix:      style.Blank(),
		Content: ranch.Spans{
			Lines: [][]ranch.Span{{{Text: text, Style: ranch.TextStyle{Color: color(level, colors)}}}},
			Wrap:  true,
		},
		Style:    colors.StreamStyle(),
		Finished: true,
	}
}

// color returns the tone color for a notice kind.
func color(level Kind, colors *uikit.Colors) ranch.Color {
	switch level {
	case Warn:
		return colors.Warning
	case Error:
		return colors.Danger
	default:
		return colors.Dim
	}
}
