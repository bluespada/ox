package threads

import (
	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"
	"github.com/bluespada/ranch-ui-kit/components"
	"github.com/bluespada/ranch-ui-kit/components/markdown"
)

// reasoningRow is a reasoning row that owns its markdown renderer as local
// state, like the assistant row, but paints every markdown color muted.
type reasoningRow struct {
	doc components.Markdown
}

func (*reasoningRow) kind() Kind { return KindReasoning }

func (r *reasoningRow) render(item Item, colors uikit.Colors, width int) ranch.Element {
	if item.Text == "" {
		return nil
	}
	r.doc.Style = mutedMarkdownStyle(colors)
	r.doc.Content = item.Text
	return r.doc.Static(width)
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
