// Package reasoning renders reasoning summary rows.
package reasoning

import (
	"fmt"

	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"
	"github.com/bluespada/ranch-ui-kit/components"

	"github.com/bluespada/ox/internal/tui/components/messages/style"
)

// Input is one reasoning row.
type Input struct {
	Text       string
	DurationMs int64
}

// Render draws a reasoning row. Collapsed, the row is one summary line:
// streaming thought is not drawn at all, so a long thought never grows the
// frame past the screen while it streams. Expanded (show) swaps the summary for
// the whole thought as muted markdown, streaming with the opacity effect until
// it settles.
func Render(doc *components.Markdown, in Input, colors *uikit.Colors, width int, sinceMs int64, streaming, show bool) ranch.Element {
	if in.Text == "" {
		return nil
	}
	if !show {
		return row(summary(in, colors), colors, !streaming)
	}
	doc.Style = style.MutedMarkdownStyle(colors)
	doc.Effect = components.Opacity
	doc.Content = in.Text
	inner := max(width-style.ReasoningChrome, 1)
	var raw ranch.Element
	if streaming {
		raw = doc.Live(inner, int(sinceMs), style.MarkdownSpeed)
	} else {
		raw = doc.Static(inner)
	}
	return row(raw, colors, !streaming)
}

// row lays a reasoning row out with blank prefix and suffix placeholders, so a
// visual style can swap them for gutters or labels without touching the
// reasoning content.
func row(content ranch.Element, colors *uikit.Colors, finished bool) ranch.Element {
	return components.MessageContent{
		PrefixStyle: components.PrefixPulsating,
		Prefix:      style.Blank(),
		Content:     content,
		Suffix:      style.Blank(),
		Style:       colors.StreamStyle(),
		Finished:    finished,
	}
}

// summary draws the collapsed reasoning row: "Thought for Ns" with the elapsed
// seconds bold, or "Thought" when the duration was not recorded.
func summary(in Input, colors *uikit.Colors) ranch.Element {
	spans := []ranch.Span{{Text: "Thought", Style: ranch.TextStyle{Color: colors.Muted}}}
	if in.DurationMs > 0 {
		spans = append(spans,
			ranch.Span{Text: " for ", Style: ranch.TextStyle{Color: colors.Muted}},
			ranch.Span{Text: FormatDuration(in.DurationMs), Style: ranch.TextStyle{Color: colors.Muted, Bold: true}},
		)
	}
	return ranch.Spans{Lines: [][]ranch.Span{spans}, Wrap: true}
}

// FormatDuration formats a reasoning duration as "12s" or "1m05s", rounding up
// so a short thought still reads as a second rather than 0s.
func FormatDuration(ms int64) string {
	secs := max((ms+999)/1000, 0)
	if secs < 60 {
		return fmt.Sprintf("%ds", secs)
	}
	return fmt.Sprintf("%dm%02ds", secs/60, secs%60)
}
