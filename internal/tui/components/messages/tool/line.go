package tool

import "github.com/bluespada/ranch"

// line draws styled runs on one line and ends with an ellipsis when the width
// it is given cannot fit them. ranch.Spans clips silently, so a long tool name
// or argument used to vanish mid-word.
type line struct {
	spans []ranch.Span
}

// lineOf wraps spans in a one-line element.
func lineOf(spans []ranch.Span) ranch.Element {
	return line{spans: spans}
}

// Measure implements ranch.Element.
func (l line) Measure(c ranch.Constraints) ranch.Size { //nolint:gocritic // interface signature
	width := 0
	for _, span := range l.spans {
		width += ranch.StringWidth(span.Text)
	}
	if c.MaxWidth > 0 {
		width = min(width, c.MaxWidth)
	}
	return ranch.Size{Width: width, Height: 1}
}

// Paint implements ranch.Element.
func (l line) Paint(p *ranch.Painter) {
	ranch.Spans{Lines: [][]ranch.Span{ellipsize(l.spans, p.Size().Width)}}.Paint(p)
}

// ellipsize cuts spans to width cells, ending with an ellipsis when anything
// had to go.
func ellipsize(spans []ranch.Span, width int) []ranch.Span {
	if width <= 0 {
		return nil
	}
	total := 0
	for _, span := range spans {
		total += ranch.StringWidth(span.Text)
	}
	if total <= width {
		return spans
	}
	budget := width - 1
	out := make([]ranch.Span, 0, len(spans)+1)
	for _, span := range spans {
		if budget <= 0 {
			break
		}
		text := ""
		used := 0
		for _, r := range span.Text {
			w := ranch.StringWidth(string(r))
			if used+w > budget {
				break
			}
			text += string(r)
			used += w
		}
		if text != "" {
			out = append(out, ranch.Span{Text: text, Style: span.Style})
		}
		budget -= used
	}
	style := ranch.TextStyle{}
	if len(out) > 0 {
		style = out[len(out)-1].Style
	}
	return append(out, ranch.Span{Text: "…", Style: style})
}
