// Package loading renders the animated loading indicator while a turn or
// compaction runs.
package loading

import (
	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"
	"github.com/bluespada/ranch-ui-kit/components"

	"github.com/bluespada/ox/internal/tui/state"
)

// Component draws a spinner and label while a turn or compaction is running,
// and an empty row otherwise so the layout does not jump. The label names the
// running tool or compaction when one is active.
type Component struct {
	Store *state.Store
}

// Render implements ranch.Component.
func (c *Component) Render() ranch.Element {
	busy := ranch.Use(c.Store, func(s *state.State) bool {
		return s.Status.Busy || s.Status.Compacting
	})
	if !busy {
		return nil
	}
	activity := ranch.Use(c.Store, func(s *state.State) string { return s.Status.Activity })
	label := "Working..."
	if activity != "" {
		label = activity
	}
	colors := uikit.UseColors()
	return ranch.Box{
		Style: ranch.BoxStyle{
			Flex:   ranch.StyleFlexRow,
			Margin: ranch.Padding{Top: 1, Bottom: 1},
		},
		Children: []ranch.Element{components.Spinner{
			Label: label,
			Style: colors.StreamStyle(),
		}},
	}
}
