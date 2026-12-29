// Package compaction renders the compaction summary row.
package compaction

import (
	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"
	"github.com/bluespada/ranch-ui-kit/components"

	"github.com/bluespada/ox/internal/tui/components/messages/style"
)

// Input is one compaction row.
type Input struct {
	TokensBefore int64
	TokensAfter  int64
	Text         string
}

// Render draws one compaction row. Collapsed it is a single line:
// "Compacted from N -> M tokens (ctrl+o to expand)" with both counts in the
// warning color; expanded it adds the summary markdown under the header. A
// compaction without a summary still renders its collapsed header.
func Render(doc *components.Markdown, in Input, colors *uikit.Colors, width int, expanded bool) ranch.Element {
	header := headerLine(in.TokensBefore, in.TokensAfter, colors, expanded)
	content := ranch.Element(header)
	if expanded && in.Text != "" {
		doc.Style = colors.MarkdownStyle()
		doc.Effect = components.Opacity
		doc.Content = in.Text
		raw := doc.Static(max(width-style.GutterWidth, 1))
		content = ranch.Box{
			Style:    ranch.BoxStyle{Flex: ranch.StyleFlexCol},
			Children: []ranch.Element{header, raw},
		}
	}
	return components.MessageContent{
		PrefixStyle: components.PrefixPulsating,
		Prefix:      style.Blank(),
		Content:     content,
		Style:       colors.StreamStyle(),
		Finished:    true,
	}
}

// headerLine draws the header line: the "Compacted from " label, the
// comma-grouped token count in the warning color, and the expand/collapse
// hint.
func headerLine(before, after int64, colors *uikit.Colors, expanded bool) ranch.Spans {
	hint := " (ctrl+o to expand)"
	if expanded {
		hint = " (ctrl+o to collapse)"
	}
	muted := ranch.TextStyle{Color: colors.Muted}
	warn := ranch.TextStyle{Color: colors.Warning, Bold: true}
	spans := []ranch.Span{
		{Text: "Compacted from ", Style: muted},
		{Text: style.GroupThousands(before), Style: warn},
		{Text: " -> ", Style: muted},
		{Text: style.GroupThousands(after), Style: warn},
		{Text: " tokens" + hint, Style: muted},
	}
	return ranch.Spans{Lines: [][]ranch.Span{spans}, Wrap: true}
}
