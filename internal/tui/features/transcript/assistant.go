package transcript

import (
	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"
	"github.com/bluespada/ranch-ui-kit/components"

	"github.com/bluespada/ox/internal/tui/state"
)

// Assistant draws the reply bullet and the markdown answer. Markdown is owned
// by the transcript so its parsed snapshot survives across frames; a streaming
// answer renders through Markdown.Live with SinceMs the age of its newest
// runes, driven by the frame clock.
type Assistant struct {
	Entry    state.Entry
	Markdown *components.Markdown
	Colors   uikit.Colors
	Width    int
	SinceMs  int
	Animate  bool
}

// Render implements ranch.Component.
func (a Assistant) Render() ranch.Element {
	contentWidth := max(a.Width-2, 1)
	a.Markdown.Effect = components.Opacity
	a.Markdown.Window = streamWindow
	var body ranch.Element
	switch {
	case a.Entry.Error != "":
		body = ranch.Text{Style: ranch.TextStyle{Color: a.Colors.Danger}, Child: a.Entry.Error}
	case a.Entry.Pending && a.Animate:
		body = a.Markdown.Live(contentWidth, a.SinceMs, streamSpeed)
	default:
		body = a.Markdown.Static(contentWidth)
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
