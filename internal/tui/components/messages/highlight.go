package messages

import (
	"github.com/bluespada/ranch"

	"github.com/bluespada/ox/internal/tui/components/sigils"
)

// highlightSigils restyles $name tokens inside the plain prose runs of a
// markdown element, leaving code, syntax runs, links, and other colored runs as
// the renderer painted them. An element with no token is returned unchanged so
// cached markdown output keeps its allocation.
func highlightSigils(el ranch.Element, base, accent ranch.Color) ranch.Element {
	box, ok := el.(ranch.Box)
	if !ok {
		return el
	}
	children := make([]ranch.Element, len(box.Children))
	changed := false
	for i, child := range box.Children {
		spans, ok := child.(ranch.Spans)
		if !ok {
			children[i] = child
			continue
		}
		lines := make([][]ranch.Span, len(spans.Lines))
		for j, line := range spans.Lines {
			var lineChanged bool
			lines[j], lineChanged = highlightSpanLine(line, base, accent)
			if lineChanged {
				changed = true
			}
		}
		spans.Lines = lines
		children[i] = spans
	}
	if !changed {
		return el
	}
	box.Children = children
	return box
}

// highlightSpanLine splits the prose spans around $name tokens and paints the
// tokens bold in the accent color. Spans with another color or a link keep the
// renderer's style untouched.
func highlightSpanLine(line []ranch.Span, base, accent ranch.Color) ([]ranch.Span, bool) {
	var out []ranch.Span
	changed := false
	for _, span := range line {
		if span.Style.Color != base || span.Style.Link != "" {
			out = append(out, span)
			continue
		}
		ranges := sigils.Tokens(span.Text)
		if len(ranges) == 0 {
			out = append(out, span)
			continue
		}
		changed = true
		start := 0
		for _, token := range ranges {
			if start < token.Start {
				plain := span
				plain.Text = span.Text[start:token.Start]
				out = append(out, plain)
			}
			highlighted := span
			highlighted.Text = span.Text[token.Start:token.End]
			highlighted.Style.Color = accent
			highlighted.Style.Bold = true
			out = append(out, highlighted)
			start = token.End
		}
		if start < len(span.Text) {
			tail := span
			tail.Text = span.Text[start:]
			out = append(out, tail)
		}
	}
	if !changed {
		return line, false
	}
	return out, true
}
