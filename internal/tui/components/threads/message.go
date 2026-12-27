package threads

import (
	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"
	"github.com/bluespada/ranch-ui-kit/components"
)

// renderUser renders a user row through the row's markdown renderer so the
// prompt text keeps markdown formatting. The leading prompt marker is escaped
// so markdown treats it as literal text rather than a block quote.
func (t *Threads) renderUser(i int, item Item, colors uikit.Colors, width int) ranch.Element {
	if item.Text == "" {
		return nil
	}
	style := colors.MarkdownStyle()
	doc := t.markdown(i)
	doc.Style = style
	doc.Content = "\\> " + item.Text
	return highlightSigils(doc.Static(width), style.Palette.Text, colors.Accent)
}

// renderAssistant renders an assistant row through the row's markdown renderer.
// A freshly streamed row fades its newest runes in with the opacity effect;
// once the settle window passes Live returns the still document.
func (t *Threads) renderAssistant(i int, item Item, colors uikit.Colors, width int, sinceMs int64, streaming bool) ranch.Element {
	if item.Text == "" {
		return nil
	}
	style := colors.MarkdownStyle()
	doc := t.markdown(i)
	doc.Style = style
	doc.Effect = components.Opacity
	doc.Content = item.Text
	if streaming {
		return highlightSigils(doc.Live(width, int(sinceMs), markdownSpeed), style.Palette.Text, colors.Accent)
	}
	return highlightSigils(doc.Static(width), style.Palette.Text, colors.Accent)
}
