// Package widget reserves the widget slot between the transcript and the
// loading indicator. It renders an empty row for now.
package widget

import (
	"github.com/bluespada/ranch"

	"github.com/bluespada/ox/internal/tui/state"
)

// Component renders the widget slot. It is empty until widgets are designed.
type Component struct {
	Store *state.Store
}

// Render implements ranch.Component. A nil element hides the slot.
func (c *Component) Render() ranch.Element {
	return nil
}
