package messages

import (
	"strconv"

	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"
	"github.com/bluespada/ranch-ui-kit/components"
)

// renderCompaction renders one compaction row. Collapsed (the default) it is a
// single line: "Compacted from N -> M tokens (ctrl+o to expand)" with both
// counts in the warning color; expanded it adds the summary markdown under the
// header. A compaction without a summary still renders its collapsed header.
func renderCompaction(doc *components.Markdown, item Item, colors *uikit.Colors, width int, expanded bool) ranch.Element {
	header := compactionHeader(item, colors, expanded)
	if !expanded || item.Text == "" {
		return &messageRow{
			prefix:   ranch.Text{Child: " "},
			content:  header,
			style:    colors.StreamStyle(),
			finished: true,
		}
	}
	doc.Style = colors.MarkdownStyle()
	doc.Content = item.Text
	raw := doc.Static(max(width-gutterWidth, 1))
	return &messageRow{
		prefix: ranch.Text{Child: " "},
		content: ranch.Box{
			Style:    ranch.BoxStyle{Flex: ranch.StyleFlexCol},
			Children: []ranch.Element{header, raw},
		},
		style:    colors.StreamStyle(),
		finished: true,
	}
}

// compactionHeader draws the header line: the "Compacted from " label, the
// comma-grouped token count in the warning color, and the expand/collapse
// hint.
func compactionHeader(item Item, colors *uikit.Colors, expanded bool) ranch.Spans {
	hint := " (ctrl+o to expand)"
	if expanded {
		hint = " (ctrl+o to collapse)"
	}
	muted := ranch.TextStyle{Color: colors.Muted}
	warn := ranch.TextStyle{Color: colors.Warning, Bold: true}
	spans := []ranch.Span{
		{Text: "Compacted from ", Style: muted},
		{Text: groupThousands(item.TokensBefore), Style: warn},
		{Text: " -> ", Style: muted},
		{Text: groupThousands(item.TokensAfter), Style: warn},
		{Text: " tokens" + hint, Style: muted},
	}
	return ranch.Spans{Lines: [][]ranch.Span{spans}, Wrap: true}
}

// groupThousands formats a token count with comma separators, such as
// "12,345".
func groupThousands(n int64) string {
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
