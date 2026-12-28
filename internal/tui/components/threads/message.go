package threads

import (
	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"
	"github.com/bluespada/ranch-ui-kit/components"
)

// gutterWidth is the columns a role gutter takes from the row: the glyph and
// the one-cell gap after it.
const gutterWidth = 2

// assistantGutter is the dim bullet drawn in front of an assistant row, the
// same agent gutter the kit's codex example uses.
func assistantGutter(colors *uikit.Colors) ranch.Element {
	return ranch.Text{Style: ranch.TextStyle{Color: colors.Foreground, Dim: true}, Child: "•"}
}

// renderUser renders a user row through the row's markdown renderer so the
// prompt text keeps markdown formatting. A heavy bar on the left spans every
// line the markdown wraps to, so the prompt reads as one block.
func (t *Threads) renderUser(i int, item Item, colors *uikit.Colors, width int) ranch.Element {
	if item.Text == "" {
		return nil
	}
	style := colors.MarkdownStyle()
	doc := t.markdown(i)
	doc.Style = style
	doc.Content = item.Text
	content := highlightSigils(doc.Static(max(width-gutterWidth, 1)), style.Palette.Text, colors.Accent)
	return ranch.Box{
		Style: ranch.BoxStyle{
			Flex:    ranch.StyleFlexCol,
			Border:  ranch.BorderStyleCustom{Left: true, Vertical: '┃'},
			Color:   colors.Accent,
			Padding: ranch.Padding{Left: 1},
		},
		Children: []ranch.Element{content},
	}
}

// renderAssistant renders an assistant row through the row's markdown renderer
// behind the agent bullet. A freshly streamed row fades its newest runes in
// with the opacity effect; once the settle window passes Live returns the still
// document.
func (t *Threads) renderAssistant(i int, item Item, colors *uikit.Colors, width int, sinceMs int64, streaming bool) ranch.Element {
	if item.Text == "" {
		return nil
	}
	style := colors.MarkdownStyle()
	doc := t.markdown(i)
	doc.Style = style
	doc.Effect = components.Opacity
	doc.Content = item.Text
	inner := max(width-gutterWidth, 1)
	var content ranch.Element
	if streaming {
		content = doc.Live(inner, int(sinceMs), markdownSpeed)
	} else {
		content = doc.Static(inner)
	}
	return components.MessageContent{
		PrefixStyle: components.PrefixShimmerWave,
		Prefix:      assistantGutter(colors),
		Content:     highlightSigils(content, style.Palette.Text, colors.Accent),
		Style:       colors.StreamStyle(),
		Finished:    !streaming,
	}
}
