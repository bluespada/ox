package threads

import (
	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"
	"github.com/bluespada/ranch-ui-kit/components"
)

// userRow is a plain user message row.
type userRow struct{}

func (*userRow) kind() Kind { return KindUser }

func (*userRow) render(item Item, colors uikit.Colors, _ int) ranch.Element {
	return ranch.Label("> "+item.Text, ranch.TextStyle{Color: colors.Foreground})
}

// messageRow is an assistant row that owns its markdown renderer as local
// state so the document worker survives across frames.
type messageRow struct {
	doc components.Markdown
}

func (*messageRow) kind() Kind { return KindAssistant }

func (m *messageRow) render(item Item, colors uikit.Colors, width int) ranch.Element {
	if item.Text == "" {
		return nil
	}
	m.doc.Style = colors.MarkdownStyle()
	m.doc.Content = item.Text
	return m.doc.Static(width)
}
