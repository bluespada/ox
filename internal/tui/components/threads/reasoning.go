package threads

import (
	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"
	"github.com/bluespada/ranch-ui-kit/components"
	"github.com/bluespada/ranch-ui-kit/components/markdown"
)

// renderReasoning renders a reasoning row through the row's markdown renderer,
// like the assistant row, but paints every markdown color muted. A freshly
// streamed row fades its newest runes in with the opacity effect.
func (t *Threads) renderReasoning(i int, item Item, colors uikit.Colors, width int, sinceMs int64, streaming bool) ranch.Element {
	if item.Text == "" {
		return nil
	}
	doc := t.markdown(i)
	doc.Style = mutedMarkdownStyle(colors)
	doc.Effect = components.Opacity
	doc.Content = item.Text
	if streaming {
		return doc.Live(width, int(sinceMs), markdownSpeed)
	}
	return doc.Static(width)
}

// mutedMarkdownStyle returns the theme's markdown style with every text,
// syntax, and rule color replaced by Muted. Code block backgrounds and borders
// stay unset so a muted fill never hides the muted text.
func mutedMarkdownStyle(colors uikit.Colors) components.MarkdownStyle {
	style := colors.MarkdownStyle()
	muted := colors.Muted
	style.Palette = markdown.Palette{
		Headings:        [6]ranch.Color{muted, muted, muted, muted, muted, muted},
		Link:            muted,
		LinkURL:         muted,
		LinkTitle:       muted,
		Code:            muted,
		CodeBlock:       muted,
		Quote:           muted,
		QuoteBorder:     muted,
		Rule:            muted,
		ListBullet:      muted,
		TaskChecked:     muted,
		TaskUnchecked:   muted,
		ListEnumeration: muted,
		Emph:            muted,
		Strong:          muted,
		Image:           muted,
		ImageText:       muted,
		Text:            muted,
		Muted:           muted,
		Dim:             muted,
		Syntax: markdown.SyntaxPalette{
			Comment:     muted,
			Keyword:     muted,
			Function:    muted,
			Variable:    muted,
			String:      muted,
			Number:      muted,
			Type:        muted,
			Operator:    muted,
			Punctuation: muted,
		},
	}
	return style
}
