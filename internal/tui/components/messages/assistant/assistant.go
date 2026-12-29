// Package assistant renders assistant message rows.
package assistant

import (
	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"
	"github.com/bluespada/ranch-ui-kit/components"

	"github.com/bluespada/ox/internal/tui/components/messages/style"
)

// Render draws an assistant row from its markdown element behind the agent
// bullet. A freshly streamed row fades its newest runes in with the opacity
// effect until it settles.
func Render(raw ranch.Element, textColor ranch.Color, colors *uikit.Colors, streaming bool) ranch.Element {
	return components.MessageContent{
		PrefixStyle: components.PrefixShimmerWave,
		Prefix:      components.Gutter{Glyph: "•", Color: colors.Foreground},
		Content:     style.HighlightSigils(raw, textColor, colors.Accent),
		Style:       colors.StreamStyle(),
		Finished:    !streaming,
	}
}
