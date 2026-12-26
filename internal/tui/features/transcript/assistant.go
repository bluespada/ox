package transcript

import (
	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"

	"github.com/bluespada/ox/internal/tui/state"
)

// Assistant draws the reply bullet and the markdown answer body.
type Assistant struct {
	Entry  state.Entry
	Body   ranch.Element
	Colors uikit.Colors
}

// Render implements ranch.Component.
func (a Assistant) Render() ranch.Element {
	var body ranch.Element
	switch {
	case a.Entry.Error != "":
		body = ranch.Text{Style: ranch.TextStyle{Color: a.Colors.Danger}, Child: a.Entry.Error}
	case a.Body != nil:
		body = a.Body
	}
	if body == nil {
		return nil
	}
	return ranch.Box{
		Style: ranch.BoxStyle{Flex: ranch.StyleFlexRow, Gap: 1},
		Children: []ranch.Element{
			ranch.Text{Style: ranch.TextStyle{Color: a.Colors.Foreground}, Child: replyGlyph},
			ranch.Box{
				Style:    ranch.BoxStyle{Flex: ranch.StyleFlexCol, Grow: 1, Shrink: 1},
				Children: []ranch.Element{body},
			},
		},
	}
}
