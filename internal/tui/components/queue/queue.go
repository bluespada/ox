// Package queue renders the prompts waiting behind the running turn. The list
// lives in the TUI's global queue store; the agent publishes the whole list on
// every change and this widget lays it out one entry per line above the
// indicator.
package queue

import (
	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"

	tuistate "github.com/bluespada/ox/internal/tui/state"
)

// Glyph starts every line, entry and hint alike, so the block reads as one
// column and its height comes from the number of entries.
const Glyph = "┋"

// Hint names the key that drains the queue back into the draft.
const Hint = "(ctrl+↓ to edit all queue messages)"

// Component draws the queue column. Mount it through a retained scope so only
// the queue changes redraw it.
type Component struct{}

// New returns the queue widget.
func New() *Component { return &Component{} }

// Render implements ranch.Component. An empty queue draws nothing, so the
// shell gives the rows back to the transcript.
func (c *Component) Render() ranch.Element {
	items := ranch.Use(tuistate.Queue, func(s *tuistate.QueueState) []string { return s.Items })
	if len(items) == 0 {
		return nil
	}
	colors := uikit.UseColors()
	rows := make([]ranch.Element, 0, len(items)+1)
	for _, text := range items {
		rows = append(rows, line(text, &colors))
	}
	rows = append(rows, line(Hint, &colors))
	return ranch.Box{
		Style:    ranch.BoxStyle{Flex: ranch.StyleFlexCol},
		Children: rows,
	}
}

// line draws one entry as a muted glyph beside the text, which clips to one
// line with an ellipsis. The text box shrinks so a narrow terminal shortens
// the text and leaves the glyph in place.
func line(text string, colors *uikit.Colors) ranch.Element {
	muted := ranch.TextStyle{Color: colors.Muted}
	return ranch.Box{
		Style: ranch.BoxStyle{Flex: ranch.StyleFlexRow, Gap: 1},
		Children: []ranch.Element{
			ranch.Text{Style: muted, Child: Glyph},
			ranch.Box{
				Style: ranch.BoxStyle{Flex: ranch.StyleFlexRow, Shrink: 1},
				Children: []ranch.Element{ranch.Text{
					Style: ranch.TextStyle{
						Color: colors.Muted,
						Wrap:  ranch.WrapStyle{Overflow: ranch.TextOverflowEllipsis, MaxLine: 1},
					},
					Child: text,
				}},
			},
		},
	}
}
