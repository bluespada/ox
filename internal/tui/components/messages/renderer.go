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
// the same measured element.
//
// A row's built element lives in slots only while the row is retained, and its
// measured height lives in heights by row index. The height memo is one int
// per row and outlives the slot, so a trimmed row still reports its extent
// without being rebuilt.
type RowRenderer struct {
	slots   []rowSlot
	heights []rowHeight
}

// rowHeight is one row's memoized height and the key it was measured under.
type rowHeight struct {
	key    rowKey
	height int
	ok     bool
}

// rowKeyFor builds the key a row's element and height both depend on.
func rowKeyFor(item Item, colors uikit.Colors, width int, opt Options, last bool) rowKey {
	return rowKey{item: item, width: width, opt: opt, colors: colors, last: last}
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
	key := rowKeyFor(item, *colors, width, opt, last)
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
	clear(r.heights)
	r.heights = r.heights[:0]
}

// Shift drops the leading n cached rows so every surviving row keeps its
// element and height at its new index after the row list lost that many rows
// from the head, as compaction does.
func (r *RowRenderer) Shift(n int) {
	if n <= 0 {
		return
	}
	if n >= len(r.slots) {
		clear(r.slots)
		r.slots = r.slots[:0]
	} else {
		copy(r.slots, r.slots[n:])
		clear(r.slots[len(r.slots)-n:])
		r.slots = r.slots[:len(r.slots)-n]
	}
	if n >= len(r.heights) {
		clear(r.heights)
		r.heights = r.heights[:0]
		return
	}
	copy(r.heights, r.heights[n:])
	clear(r.heights[len(r.heights)-n:])
	r.heights = r.heights[:len(r.heights)-n]
}

// Lazy returns the row for index: the retained element when the slot is still
// valid, a LazyRow carrying the memoized height when one is known (its Build
// renders the row on paint), or a transiently built row when neither exists.
// The returned element measures to the row's real height and paints correctly.
func (r *RowRenderer) Lazy(index int, doc *components.Markdown, item Item, colors *uikit.Colors, width int, opt Options, last bool) ranch.Element {
	key := rowKeyFor(item, *colors, width, opt, last)
	if slot, ok := r.slotAt(index); ok && slot.valid && slot.key == key && slot.mdUnchanged(doc, item, colors, width, opt) {
		return slot.el
	}
	if doc == nil && CanUseMarkdown(item) && UsesMarkdown(item, opt) {
		doc = &components.Markdown{}
	}
	if height, ok := r.Height(index, colors, item, width, opt, last); ok {
		return LazyRow{
			Height: height,
			Build: func() ranch.Element {
				return r.renderEphemeral(index, doc, item, colors, width, opt, last)
			},
		}
	}
	return r.Transient(index, doc, item, colors, width, opt, last)
}

// slotAt returns the slot pointer for index without growing the slice.
func (r *RowRenderer) slotAt(index int) (*rowSlot, bool) {
	if index < 0 || index >= len(r.slots) {
		return nil, false
	}
	return &r.slots[index], true
}

// renderEphemeral builds the row for index without touching the slot cache, so
// a lazy row's paint never retains its element.
func (r *RowRenderer) renderEphemeral(index int, doc *components.Markdown, item Item, colors *uikit.Colors, width int, opt Options, last bool) ranch.Element {
	inner, _ := renderRow(doc, item, colors, width, opt)
	if inner == nil {
		return nil
	}
	return &Row{child: wrapLast(inner, last)}
}

// Heights reports how many row heights are memoized.
func (r *RowRenderer) Heights() int { return len(r.heights) }

// Slots reports how many row slots exist and how many of them hold a built
// element.
func (r *RowRenderer) Slots() (total, built int) {
	for _, s := range r.slots {
		if s.valid && s.el != nil {
			built++
		}
	}
	return len(r.slots), built
}

// Transient builds the row for index and records its measured height without
// retaining the built element, so a row outside the retained window costs one
// int of memoized height and no rendered document.
func (r *RowRenderer) Transient(index int, doc *components.Markdown, item Item, colors *uikit.Colors, width int, opt Options, last bool) ranch.Element {
	inner, _ := renderRow(doc, item, colors, width, opt)
	if inner == nil {
		r.RememberHeight(index, colors, item, width, opt, last, 0)
		return nil
	}
	row := &Row{child: wrapLast(inner, last)}
	r.RememberHeight(index, colors, item, width, opt, last, row.MeasureHeight(width))
	return row
}

// Get returns the element built for row index, or nil when the row is empty
// or index is out of range.
func (r *RowRenderer) Get(index int) *Row {
	if index < 0 || index >= len(r.slots) {
		return nil
	}
	return r.slots[index].wrap
}

// RememberHeight records the measured height of row index under the key the
// row is built for, so an unbuilt row can still report its extent.
func (r *RowRenderer) RememberHeight(index int, colors *uikit.Colors, item Item, width int, opt Options, last bool, height int) {
	for len(r.heights) <= index {
		r.heights = append(r.heights, rowHeight{})
	}
	r.heights[index] = rowHeight{key: rowKeyFor(item, *colors, width, opt, last), height: height, ok: true}
}

// Height reports the memoized height of row index when it was measured under
// the same key as the row now, so an unbuilt row does not need a Measure.
func (r *RowRenderer) Height(index int, colors *uikit.Colors, item Item, width int, opt Options, last bool) (int, bool) {
	if index < 0 || index >= len(r.heights) {
		return 0, false
	}
	h := r.heights[index]
	if !h.ok || h.key != rowKeyFor(item, *colors, width, opt, last) {
		return 0, false
	}
	return h.height, true
}

// Trim drops the built elements of rows below the retained trailing window
// and drops rows past count, keeping the height memo. Indices stay absolute.
func (r *RowRenderer) Trim(count, keep int) {
	for i := range r.slots {
		if i >= count || i < count-keep {
			clearSlot(&r.slots[i])
		}
	}
	if len(r.slots) > count {
		clear(r.slots[count:])
		r.slots = r.slots[:count]
	}
	if len(r.heights) > count {
		clear(r.heights[count:])
		r.heights = r.heights[:count]
	}
}

func clearSlot(s *rowSlot) {
	*s = rowSlot{}
}

// UsesMarkdown reports whether the row draws through the markdown renderer
// under opt, so a row that stopped drawing markdown can release it.
func UsesMarkdown(item Item, opt Options) bool {
	if !CanUseMarkdown(item) {
		return false
	}
	switch item.Kind {
	case KindUser, KindAssistant:
		return item.Text != ""
	case KindReasoning:
		return item.Text != "" && opt.ShowReasoning
	case KindCompaction:
		return item.Text != "" && opt.Expanded
	}
	return false
}

// CanUseMarkdown reports whether the row kind draws markdown at all, so a row
// that can draw it but currently does not can release its renderer.
func CanUseMarkdown(item Item) bool {
	switch item.Kind {
	case KindUser, KindAssistant, KindReasoning, KindCompaction:
		return true
	}
	return false
}

// Row caches a transcript row's Measure result for one constraint pair, so an
// unchanged row re-measuring returns the cached size.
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

// LazyRow reports a memoized row height without building the row and builds
// it only when the frame actually paints it. A row outside the built window
// returns one, so the list extent stays arithmetic while the element stays
// unbuilt.
type LazyRow struct {
	Height int
	Build  func() ranch.Element
}

// Measure implements ranch.Element.
func (l LazyRow) Measure(c ranch.Constraints) ranch.Size { //nolint:gocritic // interface signature
	height := l.Height
	if c.MaxHeight > 0 {
		height = min(height, c.MaxHeight)
	}
	return ranch.Size{Width: c.MaxWidth, Height: height}
}

// Paint implements ranch.Element.
func (l LazyRow) Paint(p *ranch.Painter) {
	if l.Build == nil {
		return
	}
	if el := l.Build(); el != nil {
		el.Paint(p)
	}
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
			Canceled: item.Canceled,
			Expanded: opt.Expanded,
			Calls:    toolCalls(item),
		}, colors), nil
	case KindNotice:
		return notice.Render(item.Level, item.Text, colors), nil
	case KindCompaction:
		var raw ranch.Element
		if item.Text != "" && opt.Expanded {
			doc.Style = colors.MarkdownStyle()
			doc.Effect = components.Opacity
			doc.Content = item.Text
			raw = doc.Static(max(width-style.GutterWidth, 1))
		}
		return compaction.Render(doc, compaction.Input{
			TokensBefore: item.TokensBefore,
			TokensAfter:  item.TokensAfter,
			Text:         item.Text,
		}, colors, width, opt.Expanded), raw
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

// toolCalls converts a row's grouped calls for the tool renderer.
func toolCalls(item Item) []tool.Call {
	if item.Calls == nil {
		return nil
	}
	calls := make([]tool.Call, 0, len(item.Calls.Calls))
	for _, call := range item.Calls.Calls {
		calls = append(calls, tool.Call{
			Name:       call.Name,
			Args:       call.Args,
			Text:       call.Text,
			Running:    call.Running,
			Failed:     call.Failed,
			Canceled:   call.Canceled,
			DurationMs: call.DurationMs,
		})
	}
	return calls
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
