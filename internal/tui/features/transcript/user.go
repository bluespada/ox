package transcript

import (
	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"
)

// User draws one user prompt with the muted prompt glyph. The prompt is drawn
// on the terminal background with no fill.
type User struct {
	Colors uikit.Colors
	Prompt string
}

// Render implements ranch.Component.
func (u User) Render() ranch.Element {
	return ranch.Box{
		Style: ranch.BoxStyle{Flex: ranch.StyleFlexRow, Gap: 1},
		Children: []ranch.Element{
			ranch.Text{
				Style: ranch.TextStyle{Color: u.Colors.Muted},
				Child: promptGlyph,
			},
			ranch.Box{
				Style: ranch.BoxStyle{
					Flex:   ranch.StyleFlexRow,
					Grow:   1,
					Shrink: 1,
				},
				Children: []ranch.Element{
					ranch.Text{
						Style: ranch.TextStyle{Color: u.Colors.Foreground},
						Child: u.Prompt,
					},
				},
			},
		},
	}
}
