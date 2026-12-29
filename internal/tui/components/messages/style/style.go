// Package style holds the constants and helpers shared by the transcript row
// packages.
package style

import (
	"strconv"

	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"
	"github.com/bluespada/ranch-ui-kit/components"
	"github.com/bluespada/ranch-ui-kit/components/markdown"
)

// MarkdownSpeed is the runes per second the opacity window spreads over, so
// the newest runes fade in across DefaultWindow runes of stream time.
const MarkdownSpeed = 120

// GutterWidth is the columns a role gutter takes from the row: the glyph and
// the one-cell gap after it.
const GutterWidth = 2

// ReasoningChrome is the columns a reasoning row spends on its message prefix,
// suffix, and the gaps around them.
const ReasoningChrome = 4

// MutedMarkdownStyle returns the theme's markdown style with every text,
// syntax, and rule color replaced by Muted. Code block backgrounds and borders
// stay unset so a muted fill never hides the muted text.
func MutedMarkdownStyle(colors *uikit.Colors) components.MarkdownStyle {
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

// GroupThousands formats a token count with comma separators, such as
// "12,345".
func GroupThousands(n int64) string {
	if n < 1000 {
		return strconv.FormatInt(n, 10)
	}
	digits := strconv.FormatInt(n, 10)
	first := len(digits) % 3
	if first == 0 {
		first = 3
	}
	out := digits[:first]
	for i := first; i < len(digits); i += 3 {
		out += "," + digits[i:i+3]
	}
	return out
}
