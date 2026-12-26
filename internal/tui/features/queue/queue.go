// Package queue renders the queued steering and follow-up messages above the
// composer. It hides itself when the queue is empty.
package queue

import (
	"slices"

	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"

	"github.com/bluespada/ox/internal/schema/events/payload"
	"github.com/bluespada/ox/internal/tui/state"
)

// Component draws one row per queued message with its mode tag.
type Component struct {
	Store *state.Store
}

// Render implements ranch.Component. Each message is kept in its own retained
// scope keyed by its position and mode, so a queue edit rebuilds only the rows
// that changed and a steady queue builds no row. A nil element hides the slot
// when no message is queued.
func (c *Component) Render() ranch.Element {
	queued := ranch.UseEqual(c.Store, func(s *state.State) []state.Queued { return slices.Clone(s.Queue) }, slices.Equal)
	if len(queued) == 0 {
		return nil
	}
	colors := uikit.UseColors()
	return ranch.Box{
		Style:    ranch.BoxStyle{Flex: ranch.StyleFlexCol, Margin: ranch.Padding{Top: 1}},
		Children: []ranch.Element{ranch.For(queued, queueKey, func(item state.Queued) ranch.Element {
			return row(item, colors)
		})},
	}
}

// queueKey keys one queued message by its mode and text, so a queued message
// keeps its scope while the list around it changes.
func queueKey(item state.Queued) string { return item.Mode + "\x00" + item.Text }

// row draws one queued message: the return glyph, its text, and its mode tag.
func row(item state.Queued, colors uikit.Colors) ranch.Element {
	tag, tagColor := "steer", colors.Accent
	if item.Mode == payload.ModeFollowUp {
		tag, tagColor = "followup", colors.Muted
	}
	return ranch.Spans{Lines: [][]ranch.Span{{
		{Text: "⏎ ", Style: ranch.TextStyle{Color: colors.Muted}},
		{Text: item.Text, Style: ranch.TextStyle{Color: colors.Foreground}},
		{Text: "  " + tag, Style: ranch.TextStyle{Color: tagColor}},
	}}}
}
