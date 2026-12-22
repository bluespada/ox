// Package footer renders the bottom footer line: model, effort, and theme.
package footer

import (
	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"

	"github.com/bluespada/ox/internal/tui/state"
)

// Component draws the model, effort, and active theme.
type Component struct {
	Store *state.Store
}

// Render implements ranch.Component.
func (c *Component) Render() ranch.Element {
	status := ranch.Use(c.Store, func(s *state.State) state.Status { return s.Status })
	colors := uikit.UseColors()
	themeName := uikit.UseTheme().Name()

	parts := make([]ranch.Element, 0, 6)
	add := func(text string, color ranch.Color) {
		parts = append(parts, ranch.Text{Style: ranch.TextStyle{Color: color}, Child: text})
	}
	if status.Model != "" {
		model := status.Model
		if status.Effort != "" {
			model += " " + status.Effort
		}
		add(model, colors.Foreground)
		add("·", colors.Muted)
	}
	add(themeName, colors.Muted)
	add("·", colors.Muted)
	busy := ranch.Use(c.Store, func(s *state.State) bool { return s.Status.Busy })
	if busy {
		add("enter steer · ctrl+down flush queue · esc cancel", colors.Muted)
	} else {
		add("enter send · ctrl+down flush queue · ctrl+c quit", colors.Muted)
	}

	return ranch.Box{
		Style:    ranch.BoxStyle{Flex: ranch.StyleFlexRow, Gap: 1},
		Children: parts,
	}
}
