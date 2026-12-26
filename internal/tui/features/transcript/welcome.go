package transcript

import (
	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"
)

// Welcome is the startup block shown before the first prompt.
type Welcome struct {
	Colors uikit.Colors
}

// Render implements ranch.Component.
func (w Welcome) Render() ranch.Element {
	title := []ranch.Span{
		{Text: replyGlyph + " ", Style: ranch.TextStyle{Color: w.Colors.Accent}},
		{Text: "ox", Style: ranch.TextStyle{Color: w.Colors.Foreground, Bold: true}},
	}
	return ranch.Box{
		Style: ranch.BoxStyle{Flex: ranch.StyleFlexCol},
		Children: []ranch.Element{
			ranch.Spans{Lines: [][]ranch.Span{title}},
			ranch.Box{
				Style:    ranch.BoxStyle{Padding: ranch.Padding{Left: 2}},
				Children: []ranch.Element{ranch.Text{Style: ranch.TextStyle{Color: w.Colors.Muted}, Child: emptyText}},
			},
		},
	}
}
