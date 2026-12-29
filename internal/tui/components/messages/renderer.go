package messages

import (
	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"
	"github.com/bluespada/ranch-ui-kit/components"

	"github.com/bluespada/ox/internal/tui/components/messages/assistant"
	"github.com/bluespada/ox/internal/tui/components/messages/compaction"
	"github.com/bluespada/ox/internal/tui/components/messages/notice"
	"github.com/bluespada/ox/internal/tui/components/messages/reasoning"
	"github.com/bluespada/ox/internal/tui/components/messages/style"
	"github.com/bluespada/ox/internal/tui/components/messages/tool"
	"github.com/bluespada/ox/internal/tui/components/messages/user"
)

// RowRenderer memoizes rendered transcript rows for the render goroutine. A
// row is rebuilt only when its item, width, view options, trailing position,
// colors, or underlying markdown snapshot changes; an unchanged row returns
// the same measured element, so the inline list re-measuring its trailing
// window costs a lookup instead of a full row build.
type RowRenderer struct {
	slots []rowSlot
}

// rowKey is everything a row's element depends on.
type rowKey struct {
	item   Item
	width  int
	opt    Options
	colors uikit.Colors
	last   bool
}

type rowSlot struct {
	key   rowKey
	valid bool
	el    ranch.Element
	wrap  *Row
	// md is the raw markdown element last highlighted, used to detect a new
	// document snapshot from the off-loop markdown worker.
	md ranch.Element
}

// Render returns the row for index, rebuilding it only when anything it
// depends on changed. The returned element memoizes its own Measure result.
func (r *RowRenderer) Render(index int, doc *components.Markdown, item Item, colors *uikit.Colors, width int, opt Options, last bool) ranch.Element {
	for len(r.slots) <= index {
		r.slots = append(r.slots, rowSlot{})
	}
	slot := &r.slots[index]
	key := rowKey{item: item, width: width, opt: opt, colors: *colors, last: last}
	if slot.valid && slot.key == key && slot.mdUnchanged(doc, item, colors, width, opt) {
		return slot.el
	}
	inner, md := renderRow(doc, item, colors, width, opt)
	slot.key = key
	slot.valid = true
	slot.md = md
	if inner == nil {
		slot.el = nil
		slot.wrap = nil
		return nil
	}
	slot.wrap = &Row{child: wrapLast(inner, last)}
	slot.el = slot.wrap
	return slot.el
}

// Reset drops every cached row, used when the row list is replaced wholesale.
func (r *RowRenderer) Reset() {
	clear(r.slots)
	r.slots = r.slots[:0]
}

// Shift drops the leading n cached rows so every surviving row keeps its
// element at its new index after the row list lost that many rows from the
// head, as compaction does.
func (r *RowRenderer) Shift(n int) {
	if n <= 0 {
		return
	}
	if n >= len(r.slots) {
		r.Reset()
		return
	}
	copy(r.slots, r.slots[n:])
	clear(r.slots[len(r.slots)-n:])
	r.slots = r.slots[:len(r.slots)-n]
}

// Get returns the element built for row index, or nil when the row is empty
// or index is out of range.
func (r *RowRenderer) Get(index int) *Row {
	if index < 0 || index >= len(r.slots) {
		return nil
	}
	return r.slots[index].wrap
}

// Row caches a transcript row's Measure result for one constraint pair, so the
// inline list re-measuring its trailing window each frame returns the cached
// size instead of walking the row tree again.
type Row struct {
	child        ranch.Element
	size         ranch.Size
	valid        bool
	hasMaxHeight bool
	maxHeight    int
	maxWidth     int
}

// MeasureHeight reports the row's height at width, measuring its child once
// for that width and reusing the result on later frames.
func (r *Row) MeasureHeight(width int) int {
	if r.valid && r.maxWidth == width && !r.hasMaxHeight {
		return r.size.Height
	}
	r.size = r.child.Measure(ranch.Constraints{MaxWidth: width})
	r.maxWidth = width
	r.hasMaxHeight = false
	r.maxHeight = 0
	r.valid = true
	return r.size.Height
}

// mdUnchanged reports whether the row's markdown snapshot is the one it was
// built from. It touches the markdown document so a new snapshot published by
// the worker records the dependency and rebuilds the row.
func (s *rowSlot) mdUnchanged(doc *components.Markdown, item Item, colors *uikit.Colors, width int, opt Options) bool {
	if doc == nil || s.md == nil {
		return true
	}
	raw, ok := rawMarkdown(doc, item, colors, width, opt)
	if !ok {
		return true
	}
	return sameBoxIdentity(raw, s.md)
}

// rawMarkdown returns the markdown element for the row kinds that render one
// from a document snapshot, without highlighting or wrapping it. ok is false
// for rows without a static markdown element.
func rawMarkdown(doc *components.Markdown, item Item, colors *uikit.Colors, width int, opt Options) (ranch.Element, bool) {
	switch item.Kind {
	case KindUser:
		if item.Text == "" {
			return nil, false
		}
		doc.Style = colors.MarkdownStyle()
		doc.Content = item.Text
		return doc.Static(max(width-style.GutterWidth, 1)), true
	case KindAssistant:
		if item.Text == "" || opt.Streaming {
			return nil, false
		}
		doc.Style = colors.MarkdownStyle()
		doc.Effect = components.Opacity
		doc.Content = item.Text
		return doc.Static(max(width-style.GutterWidth, 1)), true
	case KindReasoning:
		if item.Text == "" || !opt.ShowReasoning || opt.Streaming {
			return nil, false
		}
		doc.Style = style.MutedMarkdownStyle(colors)
		doc.Effect = components.Opacity
		doc.Content = item.Text
		return doc.Static(max(width-style.ReasoningChrome, 1)), true
	case KindCompaction:
		if item.Text == "" || !opt.Expanded {
			return nil, false
		}
		doc.Style = colors.MarkdownStyle()
		doc.Effect = components.Opacity
		doc.Content = item.Text
		return doc.Static(max(width-style.GutterWidth, 1)), true
	default:
		return nil, false
	}
}

// renderRow builds a row and returns the raw markdown element it was built
// from, when it used one.
func renderRow(doc *components.Markdown, item Item, colors *uikit.Colors, width int, opt Options) (el, raw ranch.Element) {
	switch item.Kind {
	case KindAssistant:
		if item.Text == "" {
			return nil, nil
		}
		docStyle := colors.MarkdownStyle()
		doc.Style = docStyle
		doc.Effect = components.Opacity
		doc.Content = item.Text
		inner := max(width-style.GutterWidth, 1)
		var raw ranch.Element
		if opt.Streaming {
			raw = doc.Live(inner, int(opt.SinceMs), style.MarkdownSpeed)
		} else {
			raw = doc.Static(inner)
		}
		return assistant.Render(raw, docStyle.Palette.Text, colors, opt.Streaming), raw
	case KindReasoning:
		if item.Text == "" {
			return nil, nil
		}
		if !opt.ShowReasoning {
			return reasoning.Render(doc, reasoning.Input{Text: item.Text, DurationMs: item.DurationMs}, colors, width, opt.SinceMs, opt.Streaming, false), nil
		}
		docStyle := style.MutedMarkdownStyle(colors)
		doc.Style = docStyle
		doc.Effect = components.Opacity
		doc.Content = item.Text
		inner := max(width-style.ReasoningChrome, 1)
		var raw ranch.Element
		if opt.Streaming {
			raw = doc.Live(inner, int(opt.SinceMs), style.MarkdownSpeed)
		} else {
			raw = doc.Static(inner)
		}
		return reasoning.Render(doc, reasoning.Input{Text: item.Text, DurationMs: item.DurationMs}, colors, width, opt.SinceMs, opt.Streaming, true), raw
	case KindTool:
		return tool.Render(tool.Input{
			Name:     item.Name,
			Args:     item.Args,
			Text:     item.Text,
			Running:  item.Running,
			Failed:   item.Failed,
			Expanded: opt.Expanded,
		}, colors), nil
	case KindNotice:
		return notice.Render(item.Level, item.Text, colors), nil
	case KindCompaction:
		return compaction.Render(doc, compaction.Input{
			TokensBefore: item.TokensBefore,
			TokensAfter:  item.TokensAfter,
			Text:         item.Text,
		}, colors, width, opt.Expanded), nil
	case KindUser:
		if item.Text == "" {
			return nil, nil
		}
		docStyle := colors.MarkdownStyle()
		doc.Style = docStyle
		doc.Content = item.Text
		raw := doc.Static(max(width-style.GutterWidth, 1))
		return user.Render(raw, docStyle.Palette.Text, colors), raw
	default:
		return nil, nil
	}
}

// sameBoxIdentity reports whether two markdown elements share the same line
// slice. Markdown.Static returns the same cached element while the document is
// unchanged and a fresh Box with a new slice when the document was re-rendered.
func sameBoxIdentity(a, b ranch.Element) bool {
	abox, ok := a.(ranch.Box)
	if !ok {
		return false
	}
	bbox, ok := b.(ranch.Box)
	if !ok {
		return false
	}
	if len(abox.Children) != len(bbox.Children) {
		return false
	}
	if len(abox.Children) == 0 {
		return true
	}
	return &abox.Children[0] == &bbox.Children[0]
}

// wrapLast pads a non-trailing row with a blank line below it so successive
// rows keep a gap; the trailing row skips the pad so the shell gap is the only
// blank before the composer.
func wrapLast(el ranch.Element, last bool) ranch.Element {
	if el == nil || last {
		return el
	}
	return ranch.Box{
		Style:    ranch.BoxStyle{Padding: ranch.Padding{Bottom: 1}},
		Children: []ranch.Element{el},
	}
}

// Measure implements ranch.Element.
func (m *Row) Measure(c ranch.Constraints) ranch.Size { //nolint:gocritic // interface signature
	if m.valid && m.maxWidth == c.MaxWidth && m.hasMaxHeight == (c.MaxHeight > 0) && m.maxHeight == c.MaxHeight {
		return m.size
	}
	m.size = m.child.Measure(c)
	m.maxWidth = c.MaxWidth
	m.hasMaxHeight = c.MaxHeight > 0
	m.maxHeight = c.MaxHeight
	m.valid = true
	return m.size
}

// Paint implements ranch.Element.
func (m *Row) Paint(p *ranch.Painter) {
	m.child.Paint(p)
}
