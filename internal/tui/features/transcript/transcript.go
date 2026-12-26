// Package transcript renders the conversation transcript in the Claude Code
// shell style: one element per user prompt on a surface band, a bullet and
// streamed markdown for each assistant answer, and tool rows with their result
// under a status glyph.
package transcript

import (
	"slices"
	"time"

	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"
	"github.com/bluespada/ranch-ui-kit/components"

	"github.com/bluespada/ox/internal/tui/state"
)

const (
	// streamSpeed and streamWindow pace the fade on the newest runes of a
	// streaming answer: about 130ms from arrival to settled.
	streamSpeed  = 180
	streamWindow = 24

	// settleMs is how long the newest runes of a streamed answer animate: the
	// window at the stream speed.
	settleMs = streamWindow * 1000 / streamSpeed

	// pulsePeriodMs is one full pulse of a pending tool row's dot.
	pulsePeriodMs = 1200

	// Tool rows keep their arguments on one short line and show at most a few
	// result lines, so a large code call or listing does not bury the reply.
	maxArgRunes    = 64
	maxResultLines = 4
	maxResultRunes = 160

	promptGlyph = "❯"
	replyGlyph  = "●"
	emptyText   = "Type a prompt and press Enter."
)

// Component draws every transcript entry inside a scroll view that follows the
// end while an answer streams.
type Component struct {
	Store *state.Store

	offset  *ranch.Store[int]
	scroll  scroller
	heights map[uint64]rowHeight
	cache   map[uint64]rowElement
	rows    map[int]*rowState
	chrome  func() int
}

// rowState is the state one row owns across frames: its markdown renderer,
// whose parsed snapshot survives content changes, and the text it last showed
// with when it changed, so a pending answer streams on the frame clock from
// the change without Render reading the wall clock for its progress.
type rowState struct {
	markdown *components.Markdown
	text     string
	changed  time.Time
}

// rowHeight is the cached height of one row for a width. It is keyed by the
// entry's revision, which changes whenever the entry does, so an insert at the
// top does not invalidate the rows after it.
type rowHeight struct {
	width  int
	height int
}

// New returns a transcript reading store. chrome reports the rows the shell
// draws outside the transcript, so the scroll view follows the real viewport.
// The offset store and the per-entry caches live for the life of the
// component, never in Render.
func New(store *state.Store, chrome func() int) *Component {
	offset := ranch.NewStore(0)
	return &Component{
		Store:   store,
		offset:  offset,
		scroll:  scroller{offset: offset, pinned: true},
		heights: map[uint64]rowHeight{},
		cache:   map[uint64]rowElement{},
		rows:    map[int]*rowState{},
		chrome:  chrome,
	}
}

// rowItem is one visible transcript row and its index in the entry slice.
type rowItem struct {
	index int
	entry state.Entry
}

// Render implements ranch.Component. On the alternate screen rows are a
// virtual list, so only the rows in the viewport build and measure. Inline
// drawing leaves scrolling to the terminal scrollback and paints every row.
func (c *Component) Render() ranch.Element {
	// The dependency is the entry revision list alone: a []uint64 compares
	// with the slice fast path, while the entries themselves hold strings and
	// would be cloned and walked on every store change. The payload is read
	// once per frame after the dependency check.
	ranch.UseEqual(c.Store, func(s *state.State) []uint64 {
		revs := make([]uint64, len(s.Entries))
		for i, entry := range s.Entries {
			revs[i] = entry.Rev
		}
		return revs
	}, slices.Equal)
	entries := c.Store.Get().Entries
	inline := ranch.Use(c.Store, func(s *state.State) bool { return s.Inline })
	// busy gates every animation: a pending entry left behind by a settled
	// turn must not keep the frame clock alive on an idle screen.
	busy := ranch.Use(c.Store, func(s *state.State) bool { return s.Status.Busy })
	colors := uikit.UseColors()
	size := ranch.TerminalSize()
	width := max(size.Width-2, 1)

	// One pass over the entries marks the text each row last showed, drops
	// the placeholder rows the loading indicator replaces, and collects the
	// live revisions the caches prune against.
	// One pass over the entries builds the row list, advances the per-entry
	// row state, and drops the states of entries that are gone.
	rows := make([]rowItem, 0, len(entries))
	live := make(map[uint64]bool, len(entries))
	for i, entry := range entries {
		if entry.Rev != 0 {
			live[entry.Rev] = true
		}
		st := c.rows[i]
		if st == nil {
			st = &rowState{markdown: &components.Markdown{}}
			c.rows[i] = st
		}
		if st.text != entry.Text {
			st.text = entry.Text
			st.changed = time.Now()
		}
		if !pendingPlaceholder(entry) {
			rows = append(rows, rowItem{index: i, entry: entry})
		}
	}
	for i := range c.rows {
		if i >= len(entries) {
			delete(c.rows, i)
		}
	}
	for rev := range c.heights {
		if !live[rev] {
			delete(c.heights, rev)
		}
	}
	for rev := range c.cache {
		if !live[rev] {
			delete(c.cache, rev)
		}
	}

	if inline {
		// Inline drawing leaves scrolling to the terminal scrollback: the
		// transcript prints its full height with no internal scroll view. Rows
		// go through the same cache as the virtual list.
		if len(entries) == 0 {
			return Welcome{Colors: colors}.Render()
		}
		children := make([]ranch.Element, 0, len(rows))
		for _, row := range rows {
			children = append(children, c.cachedRow(row, colors, width, busy))
		}
		return ranch.Box{Style: ranch.BoxStyle{Flex: ranch.StyleFlexCol, Gap: 1}, Children: children}
	}

	var content ranch.Element
	extent := 0
	if len(entries) == 0 {
		content = Welcome{Colors: colors}.Render()
		extent = content.Measure(ranch.Constraints{MaxWidth: width}).Height
	} else {
		list := &itemList{
			items:   rows,
			width:   width,
			heights: c.heights,
			cache:   c.cache,
			animate: busy,
			row: func(row rowItem) ranch.Element {
				return c.rowFor(row, colors, width, busy)
			},
		}
		list.measure()
		content = list
		extent = list.extent
	}
	chrome := 0
	if c.chrome != nil {
		chrome = c.chrome()
	}
	c.scroll.follow(extent, max(size.Height-chrome, 1))
	return ranch.Box{
		Style: ranch.BoxStyle{Flex: ranch.StyleFlexCol, Grow: 1, Shrink: 1},
		Children: []ranch.Element{
			ranch.ScrollView{Offset: c.offset, Child: content},
		},
	}
}

// pendingPlaceholder reports an assistant entry that has no content yet; the
// loading indicator shows its state instead.
func pendingPlaceholder(entry state.Entry) bool {
	return entry.Role == state.RoleAssistant && entry.Pending && entry.Text == "" && entry.Error == ""
}

// itemList is the transcript as a virtual list: one item per visible entry,
// with the measured height of each row cached by entry version and width. A
// blank row between items matches the inline column gap.
type itemList struct {
	items   []rowItem
	width   int
	heights map[uint64]rowHeight
	cache   map[uint64]rowElement
	animate bool
	row     func(rowItem) ranch.Element
	extent  int
}

// rowElementKey identifies a cached row element by the entry version and the
// width it was laid out at. A settled row's element is reused across frames;
// a pending row renders every frame because its markdown ages.
type rowElementKey struct {
	version uint64
	width   int
}

type rowElement struct {
	key     rowElementKey
	element ranch.Element
}

func (l *itemList) ItemCount() int { return len(l.items) }

func (l *itemList) Item(i int) ranch.Element {
	item := l.items[i]
	if rowAnimates(item.entry, l.animate) {
		return l.row(item)
	}
	rev := item.entry.Version()
	key := rowElementKey{version: rev, width: l.width}
	if cached, ok := l.cache[rev]; ok && cached.key == key {
		return cached.element
	}
	element := l.row(item)
	l.cache[rev] = rowElement{key: key, element: element}
	return element
}

// rowAnimates reports whether a row has to rebuild every frame: a pending
// row while the turn runs, or a settled row whose markdown the kit publishes
// from its worker.
func rowAnimates(entry state.Entry, _ bool) bool {
	return entry.Pending || entryHasMarkdown(entry)
}

// entryHasMarkdown reports whether a row draws markdown through the kit.
func entryHasMarkdown(entry state.Entry) bool {
	switch entry.Role {
	case state.RoleAssistant:
		return entry.Text != "" && entry.Error == ""
	case state.RoleCompact:
		return entry.Text != ""
	}
	return false
}

// cachedRow builds or reuses the row element for one inline row. A pending
// row while the turn runs renders every frame because its markdown ages; any
// other row reuses the cached element while its version and width hold.
func (c *Component) cachedRow(row rowItem, colors uikit.Colors, width int, animate bool) ranch.Element {
	if rowAnimates(row.entry, animate) {
		return c.rowFor(row, colors, width, animate)
	}
	rev := row.entry.Version()
	key := rowElementKey{version: rev, width: width}
	if cached, ok := c.cache[rev]; ok && cached.key == key {
		return cached.element
	}
	element := c.rowFor(row, colors, width, animate)
	c.cache[rev] = rowElement{key: key, element: element}
	return element
}

// rowFor builds one transcript row. A pending assistant answer renders on the
// frame clock through components.Tick, so its newest runes settle from the
// time the text last changed and Render reads no wall clock.
func (c *Component) rowFor(row rowItem, colors uikit.Colors, width int, animate bool) ranch.Element {
	entry := row.entry
	st := c.rows[row.index]
	if st == nil {
		st = &rowState{markdown: &components.Markdown{}}
		c.rows[row.index] = st
	}
	md := st.markdown
	md.Content = entry.Text
	md.Style = colors.MarkdownStyle()
	if entry.Pending && animate {
		switch entry.Role {
		case state.RoleAssistant:
			if entry.Text != "" {
				return &components.Tick{
					Start:   st.changed,
					UntilMs: settleMs,
					Build: func(tMs int) ranch.Element {
						return rowFor(entry, md, colors, width, tMs, true)
					},
				}
			}
		case state.RoleTool:
			return &components.Tick{
				Start:   st.changed,
				UntilMs: pulsePeriodMs,
				Build: func(tMs int) ranch.Element {
					return Tool{Entry: entry, Colors: colors, Animate: true, SinceMs: tMs}.Render()
				},
			}
		}
	}
	return rowFor(entry, md, colors, width, 0, animate)
}

// ItemExtent reports the cached height of item i plus the one-row gap after
// it, measuring the row once per entry version and width.
func (l *itemList) ItemExtent(i int) int {
	item := l.items[i]
	rev := item.entry.Version()
	cached, ok := l.heights[rev]
	if !ok || cached.width != l.width {
		cached = rowHeight{
			width:  l.width,
			height: max(l.row(item).Measure(ranch.Constraints{MaxWidth: l.width}).Height, 1),
		}
		l.heights[rev] = cached
	}
	height := cached.height
	if i < len(l.items)-1 {
		height++
	}
	return height
}

// Extent reports the total height the ScrollView reads without walking the
// list per frame.
func (l *itemList) Extent() int { return l.extent }

// measure fills Extent from the cached item extents.
func (l *itemList) measure() {
	l.extent = 0
	for i := range l.items {
		l.extent += l.ItemExtent(i)
	}
}

// Measure implements ranch.Element. The ScrollView takes the virtual path and
// reads Extent instead; Paint is never called because the list only renders
// through Item.
func (l *itemList) Measure(c ranch.Constraints) ranch.Size {
	return ranch.Size{Width: l.width, Height: l.extent}
}

// Paint implements ranch.Element with no output: a ScrollView detects Virtual
// and paints the visible items through Item.
func (l *itemList) Paint(p *ranch.Painter) {}
