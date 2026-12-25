// Package transcript renders the conversation transcript in the Claude Code
// shell style: one element per user prompt on a surface band, a bullet and
// streamed markdown for each assistant answer, and tool rows with their result
// under a status glyph.
package transcript

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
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

	// Tool rows keep their arguments on one short line and show at most a few
	// result lines, so a large code call or listing does not bury the reply.
	maxArgRunes    = 64
	maxResultLines = 4
	maxResultRunes = 160

	promptGlyph = "❯"
	replyGlyph  = "●"
	emptyText   = "Type a prompt and press Enter."
)

// streamPump keeps the frame clock active while an answer streams. It paints
// nothing and stays inside the reply row, so the virtual list still paints
// rows through Item instead of a Tick wrapper.
var streamPump = ranch.Animate{
	Children:   []ranch.Element{ranch.Text{Child: ""}, ranch.Text{Child: ""}},
	DurationMs: 1,
}

// Component draws every transcript entry inside a scroll view that follows the
// end while an answer streams.
type Component struct {
	Store *state.Store

	offset  *ranch.Store[int]
	scroll  scroller
	streams map[int]streamTrack
	heights map[int]rowHeight
	cache   map[int]rowElement
	chrome  func() int
}

// streamTrack remembers the text last seen for an entry and when it arrived,
// so the newest runes animate for a short time after each delta.
type streamTrack struct {
	text string
	at   int64
}

// rowHeight is the cached height of one row: the entry version and width it
// was measured for. It is keyed by entry index, so the cache holds at most one
// record per entry.
type rowHeight struct {
	version uint64
	width   int
	height  int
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
		streams: map[int]streamTrack{},
		heights: map[int]rowHeight{},
		cache:   map[int]rowElement{},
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
	// The selector clones: entry mutations happen in place under the store
	// lock, so the render goroutine must read its own copy, never the shared
	// backing array. One copy per rendered frame beats copying on every token.
	entries := ranch.UseEqual(c.Store, func(s *state.State) []state.Entry { return slices.Clone(s.Entries) }, slices.Equal)
	inline := ranch.Use(c.Store, func(s *state.State) bool { return s.Inline })
	// busy gates every animation: a pending entry left behind by a settled
	// turn must not keep the frame clock alive on an idle screen.
	busy := ranch.Use(c.Store, func(s *state.State) bool { return s.Status.Busy })
	colors := uikit.UseColors()
	size := ranch.TerminalSize()
	width := max(size.Width-2, 1)

	// Track when each streaming answer last changed and whether any is still
	// pending. The stream clock keeps frames coming while the newest runes
	// settle.
	streaming := false
	at := make(map[int]int64)
	rows := make([]rowItem, 0, len(entries))
	for i, entry := range entries {
		if pendingPlaceholder(entry) {
			continue
		}
		rows = append(rows, rowItem{index: i, entry: entry})
		if entry.Role != state.RoleAssistant || !entry.Pending || entry.Text == "" || !busy {
			continue
		}
		streaming = true
		at[i] = c.touch(i, entry.Text)
	}
	for index := range c.streams {
		if index >= len(entries) {
			delete(c.streams, index)
		}
	}
	for index := range c.heights {
		if index >= len(entries) || pendingPlaceholder(entries[index]) {
			delete(c.heights, index)
		}
	}
	for index := range c.cache {
		if index >= len(entries) {
			delete(c.cache, index)
		}
	}

	// elapsed reports how long the answer at index i has been streaming.
	elapsed := func(index int, extraMs int) int {
		stampAt, ok := at[index]
		if !ok {
			return 0
		}
		return int(time.Since(time.Unix(0, stampAt)).Milliseconds()) + extraMs
	}

	if inline {
		// Inline drawing leaves scrolling to the terminal scrollback: the
		// transcript prints its full height with no internal scroll view. Rows
		// go through the same cache as the virtual list, so a streaming frame
		// only rebuilds the pending row.
		build := func(extraMs int) ranch.Element {
			if len(entries) == 0 {
				return welcome(colors)
			}
			children := make([]ranch.Element, 0, len(rows))
			for _, row := range rows {
				children = append(children, c.cachedRow(row, colors, width, elapsed(row.index, extraMs), busy))
			}
			return ranch.Box{Style: ranch.BoxStyle{Flex: ranch.StyleFlexCol, Gap: 1}, Children: children}
		}
		content := build(0)
		if streaming {
			start := time.Now()
			content = &components.Tick{Start: start, Build: func(tMs int) ranch.Element {
				return build(tMs)
			}}
		}
		return content
	}

	var content ranch.Element
	extent := 0
	if len(entries) == 0 {
		content = welcome(colors)
		extent = content.Measure(ranch.Constraints{MaxWidth: width}).Height
	} else {
		list := &itemList{
			items:   rows,
			width:   width,
			heights: c.heights,
			cache:   c.cache,
			animate: busy,
			row: func(row rowItem) ranch.Element {
				return rowFor(row.entry, colors, width, elapsed(row.index, 0), busy)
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
	heights map[int]rowHeight
	cache   map[int]rowElement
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
	if item.entry.Pending && l.animate {
		return l.row(item)
	}
	key := rowElementKey{version: item.entry.Version(), width: l.width}
	if cached, ok := l.cache[item.index]; ok && cached.key == key {
		return cached.element
	}
	element := l.row(item)
	l.cache[item.index] = rowElement{key: key, element: element}
	return element
}

// cachedRow builds or reuses the row element for one inline row. A pending
// row while the turn runs renders every frame because its markdown ages; any
// other row reuses the cached element while its version and width hold.
func (c *Component) cachedRow(row rowItem, colors uikit.Colors, width, sinceMs int, animate bool) ranch.Element {
	if row.entry.Pending && animate {
		return rowFor(row.entry, colors, width, sinceMs, animate)
	}
	key := rowElementKey{version: row.entry.Version(), width: width}
	if cached, ok := c.cache[row.index]; ok && cached.key == key {
		return cached.element
	}
	element := rowFor(row.entry, colors, width, sinceMs, animate)
	c.cache[row.index] = rowElement{key: key, element: element}
	return element
}

// ItemExtent reports the cached height of item i plus the one-row gap after
// it, measuring the row once per entry version and width.
func (l *itemList) ItemExtent(i int) int {
	item := l.items[i]
	cached, ok := l.heights[item.index]
	if !ok || cached.version != item.entry.Version() || cached.width != l.width {
		cached = rowHeight{
			version: item.entry.Version(),
			width:   l.width,
			height:  max(l.row(item).Measure(ranch.Constraints{MaxWidth: l.width}).Height, 1),
		}
		l.heights[item.index] = cached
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

// welcome is the startup block shown before the first prompt.
func welcome(colors uikit.Colors) ranch.Element {
	title := []ranch.Span{
		{Text: replyGlyph + " ", Style: ranch.TextStyle{Color: colors.Accent}},
		{Text: "ox", Style: ranch.TextStyle{Color: colors.Foreground, Bold: true}},
	}
	return ranch.Box{
		Style: ranch.BoxStyle{Flex: ranch.StyleFlexCol},
		Children: []ranch.Element{
			ranch.Spans{Lines: [][]ranch.Span{title}},
			ranch.Box{
				Style:    ranch.BoxStyle{Padding: ranch.Padding{Left: 2}},
				Children: []ranch.Element{ranch.Text{Style: ranch.TextStyle{Color: colors.Muted}, Child: emptyText}},
			},
		},
	}
}

// rowFor builds the element for entry i. animate is true while the turn is
// running: only then does a pending row pulse or stream, so a pending entry
// left on an idle screen draws still.
func rowFor(entry state.Entry, colors uikit.Colors, width, sinceMs int, animate bool) ranch.Element {
	switch entry.Role {
	case state.RoleUser:
		return userRow(colors, entry.Text)
	case state.RoleAssistant:
		return assistantRow(entry, colors, width, sinceMs, animate)
	case state.RoleTool:
		return toolRow(colors, entry, animate)
	case state.RoleCompact:
		return compactRow(entry, colors, width)
	default:
		return infoRow(colors, entry.Text)
	}
}

// userRow draws one user prompt with the muted prompt glyph. The prompt is
// drawn on the terminal background with no fill.
func userRow(colors uikit.Colors, prompt string) ranch.Element {
	return ranch.Box{
		Style: ranch.BoxStyle{Flex: ranch.StyleFlexRow, Gap: 1},
		Children: []ranch.Element{
			ranch.Text{
				Style: ranch.TextStyle{Color: colors.Muted},
				Child: promptGlyph,
			},
			ranch.Box{
				Style: ranch.BoxStyle{
					Flex:   ranch.StyleFlexRow,
					Grow:   1,
					Shrink: 1,
				},
				Children: []ranch.Element{
					ranch.Text{
						Style: ranch.TextStyle{Color: colors.Foreground},
						Child: prompt,
					},
				},
			},
		},
	}
}

// assistantRow draws the reply bullet and the markdown answer. A streaming
// answer renders through Markdown.Live so only the newest runes animate.
func assistantRow(entry state.Entry, colors uikit.Colors, width, sinceMs int, animate bool) ranch.Element {
	contentWidth := max(width-2, 1)
	var body ranch.Element
	switch {
	case entry.Error != "":
		body = ranch.Text{Style: ranch.TextStyle{Color: colors.Danger}, Child: entry.Error}
	case entry.Pending && animate:
		md := components.Markdown{
			Content: entry.Text,
			Style:   colors.MarkdownStyle(),
			Effect:  components.Opacity,
			Window:  streamWindow,
		}
		body = ranch.Stack{Children: []ranch.Element{
			md.Live(contentWidth, sinceMs, streamSpeed),
			ranch.Positioned{Child: streamPump, Width: 1, Height: 1},
		}}
	default:
		md := components.Markdown{
			Content: entry.Text,
			Style:   colors.MarkdownStyle(),
			Effect:  components.Opacity,
		}
		body = md.Static(contentWidth)
	}
	return ranch.Box{
		Style: ranch.BoxStyle{Flex: ranch.StyleFlexRow, Gap: 1},
		Children: []ranch.Element{
			ranch.Text{Style: ranch.TextStyle{Color: colors.Foreground}, Child: replyGlyph},
			ranch.Box{
				Style:    ranch.BoxStyle{Flex: ranch.StyleFlexCol, Grow: 1, Shrink: 1},
				Children: []ranch.Element{body},
			},
		},
	}
}

// touch records the text last seen for entry index and returns the time it
// changed in Unix nanoseconds.
func (c *Component) touch(index int, text string) int64 {
	track, ok := c.streams[index]
	if !ok || track.text != text {
		track = streamTrack{text: text, at: time.Now().UnixNano()}
		c.streams[index] = track
	}
	return track.at
}

// toolRow draws a tool call with an animated spinner glyph while it runs, a
// check glyph when it succeeds, or an error glyph when it fails, followed by
// the tool name, arguments, and the result or error line.
func toolRow(colors uikit.Colors, entry state.Entry, animate bool) ranch.Element {
	glyph, nameColor := toolGlyph(colors, entry, animate)
	header := []ranch.Span{
		{Text: entry.Name, Style: ranch.TextStyle{Color: nameColor, Bold: true}},
	}
	if args := argsSummary(entry.Args); args != "" {
		argsColor := colors.Muted
		switch {
		case entry.Error != "":
			argsColor = colors.Danger
		case entry.Cancelled:
			argsColor = colors.Warning
		}
		header = append(header, ranch.Span{Text: "(" + args + ")", Style: ranch.TextStyle{Color: argsColor}})
	}
	status, statusColor := "", colors.Muted
	switch {
	case entry.Pending:
	case entry.Cancelled:
		status, statusColor = "cancelled", colors.Warning
	case entry.Error != "":
		status, statusColor = shorten(entry.Error), colors.Danger
	default:
		status = shorten(entry.Result)
	}
	children := []ranch.Element{
		ranch.Box{
			Style: ranch.BoxStyle{Flex: ranch.StyleFlexRow, Gap: 1},
			Children: []ranch.Element{
				glyph,
				ranch.Spans{Lines: [][]ranch.Span{header}},
			},
		},
	}
	if status != "" {
		children = append(children, ranch.Box{
			Style:    ranch.BoxStyle{Flex: ranch.StyleFlexRow, Padding: ranch.Padding{Left: 2}},
			Children: []ranch.Element{ranch.Text{Style: ranch.TextStyle{Color: statusColor}, Child: "⎿  " + status}},
		})
	}
	return ranch.Box{Style: ranch.BoxStyle{Flex: ranch.StyleFlexCol}, Children: children}
}

// toolGlyph returns the leading dot glyph and name color for a tool entry: a
// pulsing accent dot while pending, success color when done, warning when
// cancelled, and error color when failed.
func toolGlyph(colors uikit.Colors, entry state.Entry, animate bool) (ranch.Element, ranch.Color) {
	switch {
	case entry.Pending && animate:
		return pulseGlyph(colors), colors.Foreground
	case entry.Pending:
		return dotGlyph(colors.Muted), colors.Foreground
	case entry.Cancelled:
		return dotGlyph(colors.Warning), colors.Warning
	case entry.Error != "":
		return dotGlyph(colors.Danger), colors.Danger
	default:
		return dotGlyph(colors.Success), colors.Foreground
	}
}

// dotGlyph draws the reply dot in one color.
func dotGlyph(color ranch.Color) ranch.Element {
	return ranch.Text{Style: ranch.TextStyle{Color: color}, Child: replyGlyph}
}

// pulseGlyph draws the reply dot pulsing between the accent and muted colors
// on the frame clock while a tool runs.
func pulseGlyph(colors uikit.Colors) ranch.Element {
	return ranch.Animate{
		Children: []ranch.Element{
			dotGlyph(colors.Accent),
			dotGlyph(colors.Muted),
		},
		DurationMs: 1200,
		Transition: ranch.TransitionTween,
		Ease:       ranch.EaseLinear,
	}
}

// argsSummary renders tool arguments on one short line. JSON arguments with a
// command, query, or path field show that field; JSON with only code and a
// status (a codemode call whose status goes to the loading indicator) shows
// nothing; anything else is flattened to one line and truncated.
func argsSummary(args string) string {
	if args == "" {
		return ""
	}
	var fields struct {
		Code    string `json:"code"`
		Command string `json:"command"`
		Query   string `json:"query"`
		Path    string `json:"path"`
		Status  string `json:"status"`
	}
	if json.Unmarshal([]byte(args), &fields) == nil {
		if fields.Code != "" || fields.Status != "" {
			for _, candidate := range []string{fields.Command, fields.Query, fields.Path} {
				if candidate != "" {
					return truncate(candidate, maxArgRunes)
				}
			}
			return ""
		}
		for _, candidate := range []string{fields.Command, fields.Query, fields.Path} {
			if candidate != "" {
				return truncate(candidate, maxArgRunes)
			}
		}
	}
	return truncate(strings.Join(strings.Fields(args), " "), maxArgRunes)
}

// shorten limits a tool result or error to a few short lines and reports how
// many lines were hidden.
func shorten(text string) string {
	if text == "" {
		return ""
	}
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	hidden := 0
	if len(lines) > maxResultLines {
		hidden = len(lines) - maxResultLines
		lines = lines[:maxResultLines]
	}
	for i, line := range lines {
		lines[i] = truncate(line, maxResultRunes)
	}
	if hidden > 0 {
		lines = append(lines, fmt.Sprintf("… +%d lines", hidden))
	}
	return strings.Join(lines, "\n")
}

func truncate(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit-1]) + "…"
}

// compactRow draws a compaction checkpoint: a one-line header with the before
// and after token counts, then the summary markdown the model now carries.
func compactRow(entry state.Entry, colors uikit.Colors, width int) ranch.Element {
	label := fmt.Sprintf("[compacted] %s → %s tokens", tokenCount(entry.TokensBefore), tokenCount(entry.TokensAfter))
	children := []ranch.Element{
		ranch.Text{Style: ranch.TextStyle{Color: colors.Accent, Bold: true}, Child: label},
	}
	if entry.Text != "" {
		md := components.Markdown{Content: entry.Text, Style: colors.MarkdownStyle()}
		children = append(children, ranch.Box{
			Style:    ranch.BoxStyle{Padding: ranch.Padding{Left: 2}},
			Children: []ranch.Element{md.Static(max(width-2, 1))},
		})
	}
	return ranch.Box{Style: ranch.BoxStyle{Flex: ranch.StyleFlexCol}, Children: children}
}

// tokenCount formats a token count with thousands separators, matching the
// count pi shows on a compaction notice.
func tokenCount(n int) string {
	digits := strconv.Itoa(n)
	if n < 0 {
		return digits
	}
	for i := len(digits) - 3; i > 0; i -= 3 {
		digits = digits[:i] + "," + digits[i:]
	}
	return digits
}

// infoRow draws a muted system note, such as a slash command reply.
func infoRow(colors uikit.Colors, note string) ranch.Element {
	return ranch.Box{
		Style:    ranch.BoxStyle{Padding: ranch.Padding{Left: 2}},
		Children: []ranch.Element{ranch.Text{Style: ranch.TextStyle{Color: colors.Muted}, Child: note}},
	}
}
