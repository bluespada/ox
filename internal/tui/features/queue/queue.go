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

// Render implements ranch.Component. A nil element hides the slot when no
// message is queued, so the widget never leaves an empty row behind.
func (c *Component) Render() ranch.Element {
	queued := ranch.UseEqual(c.Store, func(s *state.State) []state.Queued { return slices.Clone(s.Queue) }, slices.Equal)
	if len(queued) == 0 {
		return nil
	}
	colors := uikit.UseColors()
	rows := make([]ranch.Element, 0, len(queued))
	for _, item := range queued {
		tag := "steer"
		tagColor := colors.Accent
		if item.Mode == payload.ModeFollowUp {
			tag = "followup"
			tagColor = colors.Muted
		}
		rows = append(rows, ranch.Spans{Lines: [][]ranch.Span{{
			{Text: "⏎ ", Style: ranch.TextStyle{Color: colors.Muted}},
			{Text: item.Text, Style: ranch.TextStyle{Color: colors.Foreground}},
			{Text: "  " + tag, Style: ranch.TextStyle{Color: tagColor}},
		}}})
	}
	return ranch.Box{
		Style:    ranch.BoxStyle{Flex: ranch.StyleFlexCol, Margin: ranch.Padding{Top: 1}},
		Children: rows,
	}
}
