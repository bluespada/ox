// Package user renders user prompt rows.
package user

import (
	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"

	"github.com/bluespada/ox/internal/tui/components/messages/style"
)

// Render draws a user row from its markdown element so the prompt text keeps
// markdown formatting. A heavy bar on the left spans every line the markdown
// wraps to, so the prompt reads as one block.
func Render(raw ranch.Element, textColor ranch.Color, colors *uikit.Colors) ranch.Element {
	return ranch.Box{
		Style: ranch.BoxStyle{
			Flex:    ranch.StyleFlexCol,
			Border:  ranch.BorderStyleCustom{Left: true, Vertical: '┃'},
			Color:   colors.Accent,
			Padding: ranch.Padding{Left: 1},
		},
		Children: []ranch.Element{style.HighlightSigils(raw, textColor, colors.Accent)},
	}
}
