package threads

import (
	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"
	"github.com/bluespada/ranch-ui-kit/components"
)

// renderUser renders a plain user message row.
func renderUser(item Item, colors uikit.Colors) ranch.Element {
	return ranch.Label("> "+item.Text, ranch.TextStyle{Color: colors.Foreground})
}

// renderAssistant renders an assistant row through the row's markdown renderer.
// A freshly streamed row fades its newest runes in with the opacity effect;
// once the settle window passes Live returns the still document.
func (t *Threads) renderAssistant(i int, item Item, colors uikit.Colors, width int, sinceMs int64, streaming bool) ranch.Element {
	if item.Text == "" {
		return nil
	}
	doc := t.markdown(i)
	doc.Style = colors.MarkdownStyle()
	doc.Effect = components.Opacity
	doc.Content = item.Text
	if streaming {
		return doc.Live(width, int(sinceMs), markdownSpeed)
	}
	return doc.Static(width)
}
