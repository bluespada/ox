package threads

import (
	"fmt"

	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"
	"github.com/bluespada/ranch-ui-kit/components"
	"github.com/bluespada/ranch-ui-kit/components/markdown"
)

// renderReasoning renders a reasoning row through the row's markdown renderer,
// like the assistant row, but paints every markdown color muted. A freshly
// streamed row fades its newest runes in with the opacity effect. Once the row
// settles it collapses to a "Thought for Ns" summary unless ShowReasoning is
// set, so the transcript does not keep the whole thought inline.
func (t *Threads) renderReasoning(i int, item Item, colors uikit.Colors, width int, sinceMs int64, streaming, show bool) ranch.Element {
	if item.Text == "" {
		return nil
	}
	if !streaming && !show {
		return reasoningRow(reasoningSummary(item, colors), colors, true)
	}
	doc := t.markdown(i)
	doc.Style = mutedMarkdownStyle(colors)
	doc.Effect = components.Opacity
	doc.Content = item.Text
	inner := max(width-reasoningChrome, 1)
	if streaming {
		return reasoningRow(doc.Live(inner, int(sinceMs), markdownSpeed), colors, false)
	}
	return reasoningRow(doc.Static(inner), colors, true)
}

// reasoningChrome is the columns a reasoning row spends on its message
// prefix, suffix, and the gaps around them.
const reasoningChrome = 4

// reasoningRow lays a reasoning row out through MessageContent with blank
// prefix and suffix placeholders, so a visual style can swap them for gutters
// or labels without touching the reasoning content.
func reasoningRow(content ranch.Element, colors uikit.Colors, finished bool) ranch.Element {
	return components.MessageContent{
		PrefixStyle: components.PrefixPulsating,
		Prefix:      ranch.Text{Child: " "},
		Content:     content,
		Suffix:      ranch.Text{Child: " "},
		Style:       colors.StreamStyle(),
		Finished:    finished,
	}
}

// reasoningSummary draws the collapsed reasoning row: "Thought for Ns" with
// the elapsed seconds bold, or "Thought" when the duration was not recorded.
func reasoningSummary(item Item, colors uikit.Colors) ranch.Element {
	spans := []ranch.Span{{Text: "Thought", Style: ranch.TextStyle{Color: colors.Muted}}}
	if item.DurationMs > 0 {
		spans = append(spans,
			ranch.Span{Text: " for ", Style: ranch.TextStyle{Color: colors.Muted}},
			ranch.Span{Text: formatThoughtDuration(item.DurationMs), Style: ranch.TextStyle{Color: colors.Muted, Bold: true}},
		)
	}
	return ranch.Spans{Lines: [][]ranch.Span{spans}}
}

// formatThoughtDuration formats a reasoning duration as "12s" or "1m05s",
// rounding up so a short thought still reads as a second rather than 0s.
func formatThoughtDuration(ms int64) string {
	secs := max((ms+999)/1000, 0)
	if secs < 60 {
		return fmt.Sprintf("%ds", secs)
	}
	return fmt.Sprintf("%dm%02ds", secs/60, secs%60)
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
