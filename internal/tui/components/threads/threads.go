// Package threads renders the conversation transcript.
package threads

import (
	"sync/atomic"
	"time"

	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"
	"github.com/bluespada/ranch-ui-kit/components"

	"github.com/bluespada/ox/internal/tui/components/messages"
	tuistate "github.com/bluespada/ox/internal/tui/state"
)

// docRetain is how many trailing rows keep their markdown renderer. Older docs
// are dropped so a long transcript does not hold renderers for rows the list
// clipped away.
const docRetain = 256

// Kind and Item are the row model of the messages package; the aliases keep
// the pane's public surface stable.
type Kind = messages.Kind

const (
	KindUser       = messages.KindUser
	KindAssistant  = messages.KindAssistant
	KindTool       = messages.KindTool
	KindReasoning  = messages.KindReasoning
	KindNotice     = messages.KindNotice
	KindCompaction = messages.KindCompaction
)

type Item = messages.Item

// NoticeKind is the tone of a notice row.
type NoticeKind = messages.NoticeKind

const (
	NoticeInfo  = messages.NoticeInfo
	NoticeWarn  = messages.NoticeWarn
	NoticeError = messages.NoticeError
)

// state holds the transcript in two regions: Frozen is the locally stored
// transcript, replaced only when a request commits (or a replay loads rows),
// and Delta is the current request's in-flight stream, appended to as deltas
// and tool events arrive. Both slices are replaced, never mutated in place, so
// a selector can compare them by backing array in O(1).
type state struct {
	Frozen []Item
	Delta  []Item
}

// sameItems compares two published slices by backing array. Every update
// assigns a fresh slice, so an unchanged region keeps the same backing array
// and its scopes stay clean while the other region changes.
func sameItems(a, b []Item) bool {
	if len(a) != len(b) {
		return false
	}
	return len(a) == 0 || &a[0] == &b[0]
}

// Threads is the transcript pane. Its committed rows render through a ListView
// builder in the enclosing scope, so only rows in the viewport are built and
// painted. The in-flight delta rows render as an append-only column below the
// frozen region. docs holds one markdown renderer per frozen row and deltaDocs
// one per delta row, both owned by the render goroutine so a row's document
// and prefix cache survive across frames.
type Threads struct {
	store     *ranch.Store[state]
	delta     *deltaPane
	inline    *inlinePane
	docs      []*components.Markdown
	deltaDocs []*components.Markdown
	offset    *ranch.Store[int]
	follow    *components.Follower
	clip      atomic.Int64
	extent    atomic.Int64
	// deltaHeight is the delta region's measured height in rows, written by
	// deltaPane when it renders so the frozen viewport can subtract it.
	deltaHeight atomic.Int64
	// clock ticks while a markdown row settles so the frame redraws the fade.
	clock *ranch.Store[int64]
	live  *ranch.Store[liveState]
	// frozenRows and deltaRows memoize row elements and measured heights, so
	// re-measuring an unchanged row is a lookup rather than a rebuild.
	frozenRows *messages.RowRenderer
	deltaRows  *messages.RowRenderer
	// reasoningStart is the unix millisecond the trailing reasoning row began
	// streaming, or zero when no reasoning row is open.
	reasoningStart atomic.Int64
	// docsLen and deltaDocsLen are the row counts the doc slices were last
	// trimmed for.
	docsLen      int
	deltaDocsLen int
}

// inlinePane renders the frozen rows and the in-flight delta as one ListView
// for inline mode. Both share one extent and offset so a growing delta scrolls
// the terminal window once instead of laying two measured regions over each
// other.
type inlinePane struct {
	threads *Threads
}

// Render implements ranch.Component.
func (p *inlinePane) Render() ranch.Element {
	t := p.threads
	frozen := ranch.UseEqual(t.store, func(s *state) []Item { return s.Frozen }, sameItems)
	delta := ranch.UseEqual(t.store, func(s *state) []Item { return s.Delta }, sameItems)
	expanded := ranch.Use(tuistate.View, func(s *tuistate.ViewState) bool { return s.ToolsExpanded })
	showReasoning := ranch.Use(tuistate.View, func(s *tuistate.ViewState) bool { return s.ShowReasoning })
	colors := uikit.UseColors()
	width := max(ranch.TerminalSize().Width, 1)
	now := ranch.Use(t.clock, func(v *int64) int64 { return *v })
	live := t.liveTimes()
	syncDocs(&t.docs, &t.docsLen, len(frozen))
	syncDocs(&t.deltaDocs, &t.deltaDocsLen, len(delta))
	total := len(frozen) + len(delta)
	row := func(i int) ranch.Element {
		if i < 0 || i >= total {
			return nil
		}
		if i < len(frozen) {
			last := i == len(frozen)-1 && len(delta) == 0
			return t.frozenRows.Render(i, markdownAt(&t.docs, i), frozen[i], &colors, width, messages.Options{Expanded: expanded, ShowReasoning: showReasoning}, last)
		}
		j := i - len(frozen)
		sinceMs, streaming := int64(0), false
		if at, ok := live[j]; ok {
			sinceMs, streaming = now-at, true
		}
		return t.deltaRows.Render(j, markdownAt(&t.deltaDocs, j), delta[j], &colors, width, messages.Options{
			Expanded:      expanded,
			ShowReasoning: showReasoning,
			SinceMs:       sinceMs,
			Streaming:     streaming,
		}, j == len(delta)-1)
	}
	// Inline draws every row, so build the memoized rows once per change to
	// register each markdown renderer's document store as a dependency of
	// this scope; the list itself paints them.
	for i := range total {
		row(i)
	}
	return ranch.ListView{
		Offset: t.offset,
		Count:  total,
		Order:  ranch.OrderDesc,
		Row:    row,
	}
}

// liveState records when each delta row last received stream text and whether
// the fade ticker is running.
type liveState struct {
	Times   map[int]int64
	Ticking bool
}

// New returns a transcript pane with the given initial frozen rows.
func New(items ...Item) *Threads {
	offset := ranch.NewStore(0)
	threads := &Threads{
		store:      ranch.NewStore(state{Frozen: append([]Item(nil), items...)}),
		offset:     offset,
		follow:     components.NewFollower(offset),
		clock:      ranch.NewStore(int64(0)),
		live:       ranch.NewStore(liveState{Times: make(map[int]int64)}),
		frozenRows: &messages.RowRenderer{},
		deltaRows:  &messages.RowRenderer{},
	}
	threads.delta = &deltaPane{threads: threads}
	threads.inline = &inlinePane{threads: threads}
	offset.Subscribe(func() {
		threads.follow.Follow(int(threads.extent.Load()), threads.frozenViewport())
	})
	return threads
}

// frozenViewport reports the rows the frozen list is clipped to: the viewport
// the shell sized for the transcript minus the rows the delta region takes.
func (t *Threads) frozenViewport() int {
	clip := int(t.clip.Load())
	if clip <= 0 {
		return 0
	}
	return max(clip-int(t.deltaHeight.Load()), 0)
}

// touch marks a row as freshly streamed and keeps the fade ticker running
// until every touched row has settled. Only the trailing streaming row fades:
// a row that already settled, or an earlier row the stream moved past, is
// dropped here so its cached element keeps painting without a per-tick
// rebuild.
func (t *Threads) touch(index int) {
	now := time.Now().UnixMilli()
	start := false
	last := len(t.store.Get().Delta) - 1
	t.live.Update(func(s *liveState) {
		next := make(map[int]int64, 2)
		for at, since := range s.Times {
			if at == last || at == index {
				next[at] = since
			}
		}
		next[index] = now
		s.Times = next
		if !s.Ticking {
			s.Ticking = true
			start = true
		}
	})
	if start {
		ranch.Go(t.tick)
	}
	t.clock.Set(now)
}

func (t *Threads) tick() {
	ticker := time.NewTicker(components.DefaultFrameMs * time.Millisecond)
	defer ticker.Stop()
	settle := int64(components.DefaultWindow*1000/messages.MarkdownSpeed + components.DefaultFrameMs)
	for range ticker.C {
		now := time.Now().UnixMilli()
		active := false
		t.live.Update(func(s *liveState) {
			next := make(map[int]int64, len(s.Times))
			for index, at := range s.Times {
				if now-at < settle {
					active = true
					next[index] = at
				}
			}
			s.Times = next
			if !active {
				s.Ticking = false
			}
		})
		t.clock.Set(now)
		if !active {
			return
		}
	}
}

// liveTimes returns the published map. Times is only replaced, never mutated,
// so a snapshot taken here stays safe to read while the tick worker publishes
// the next one.
func (t *Threads) liveTimes() map[int]int64 {
	s := t.live.Get()
	if len(s.Times) == 0 {
		return nil
	}
	return s.Times
}

func (t *Threads) resetLive() {
	t.live.Update(func(s *liveState) {
		s.Times = make(map[int]int64)
	})
}

// SetViewport sets the rows the transcript is clipped to. Zero means the
// transcript is drawn unclipped, as in inline mode.
func (t *Threads) SetViewport(rows int) {
	t.clip.Store(int64(rows))
}

// SetItems replaces the frozen transcript rows and drops any in-flight delta.
func (t *Threads) SetItems(items []Item) {
	t.resetLive()
	t.reasoningStart.Store(0)
	t.store.Update(func(s *state) {
		s.Frozen = append([]Item(nil), items...)
		s.Delta = nil
	})
}

// Append adds one committed row to the frozen transcript. Locally stored rows
// such as errors and offline prompts go here; streamed request rows go through
// StartTurn and the delta updates instead.
func (t *Threads) Append(item Item) {
	t.store.Update(func(s *state) {
		s.Frozen = append(cloneItems(s.Frozen), item)
	})
}

// StartTurn appends the user's prompt row to the delta region so the whole
// in-flight request renders there and freezes together on Commit.
func (t *Threads) StartTurn(text string) {
	t.store.Update(func(s *state) {
		s.Delta = append(cloneItems(s.Delta), Item{Kind: KindUser, Text: text})
	})
}

// Commit freezes the in-flight delta rows into the stored transcript. It runs
// when a request ends, so the frozen region changes only once per request.
func (t *Threads) Commit() {
	t.reasoningStart.Store(0)
	t.resetLive()
	t.store.Update(func(s *state) {
		if len(s.Delta) == 0 {
			return
		}
		frozen := cloneItems(s.Frozen)
		s.Frozen = append(frozen, s.Delta...) //nolint:gocritic // frozen is a fresh clone, not the published backing array
		s.Delta = nil
	})
}

// AppendText adds streaming assistant text to the delta region, extending the
// trailing delta assistant row when one is already last. Delta rows are copied
// before they change so a Snapshot taken on another goroutine keeps reading
// the older backing array.
func (t *Threads) AppendText(delta string) {
	if delta == "" {
		return
	}
	t.FinishReasoning()
	touched := -1
	t.store.Update(func(s *state) {
		items := cloneItems(s.Delta)
		if n := len(items); n > 0 && items[n-1].Kind == KindAssistant {
			items[n-1].Text += delta
			touched = n - 1
			s.Delta = items
			return
		}
		items = append(items, Item{Kind: KindAssistant, Text: delta})
		touched = len(items) - 1
		s.Delta = items
	})
	t.touch(touched)
}

// AppendReasoning adds streaming reasoning text to the delta region, extending
// the trailing delta reasoning row when one is already last.
func (t *Threads) AppendReasoning(delta string) {
	if delta == "" {
		return
	}
	touched := -1
	started := false
	t.store.Update(func(s *state) {
		items := cloneItems(s.Delta)
		if n := len(items); n > 0 && items[n-1].Kind == KindReasoning {
			items[n-1].Text += delta
			touched = n - 1
			s.Delta = items
			return
		}
		items = append(items, Item{Kind: KindReasoning, Text: delta})
		touched = len(items) - 1
		started = true
		s.Delta = items
	})
	if started {
		t.reasoningStart.Store(time.Now().UnixMilli())
	}
	t.touch(touched)
}

// FinishReasoning stamps the elapsed streaming time on the trailing delta
// reasoning row and closes the reasoning clock, so a settled row can show its
// summary.
func (t *Threads) FinishReasoning() {
	start := t.reasoningStart.Swap(0)
	if start == 0 {
		return
	}
	elapsed := max(time.Now().UnixMilli()-start, 0)
	t.store.Update(func(s *state) {
		items := cloneItems(s.Delta)
		for i := len(items) - 1; i >= 0; i-- {
			if items[i].Kind == KindReasoning {
				items[i].DurationMs = elapsed
				s.Delta = items
				return
			}
		}
	})
}

// StartTool appends a tool row for a call that just started to the delta
// region.
func (t *Threads) StartTool(name, args string) {
	t.FinishReasoning()
	t.store.Update(func(s *state) {
		s.Delta = append(cloneItems(s.Delta), Item{Kind: KindTool, Name: name, Args: args, Running: true})
	})
}

// FinishTool updates the latest matching delta tool row with its result or
// error.
func (t *Threads) FinishTool(name, result, errText string) {
	text := result
	if errText != "" {
		text = errText
	}
	t.store.Update(func(s *state) {
		items := cloneItems(s.Delta)
		for i := len(items) - 1; i >= 0; i-- {
			if items[i].Kind != KindTool || items[i].Name != name {
				continue
			}
			items[i].Text = text
			items[i].Running = false
			items[i].Failed = errText != ""
			s.Delta = items
			return
		}
		items = append(items, Item{Kind: KindTool, Name: name, Text: text, Failed: errText != ""})
		s.Delta = items
	})
}

// Compact drops the leading rows a compaction superseded and appends its
// summary row. Rows appended after the compaction started, including the open
// delta, stay after the summary.
func (t *Threads) Compact(dropped int, tokensBefore, tokensAfter int64, summary string) {
	if dropped < 0 {
		dropped = 0
	}
	item := Item{Kind: KindCompaction, TokensBefore: tokensBefore, TokensAfter: tokensAfter, Text: summary}
	t.store.Update(func(s *state) {
		frozen := cloneItems(s.Frozen)
		delta := cloneItems(s.Delta)
		total := len(frozen) + len(delta)
		if dropped > total {
			dropped = total
		}
		switch {
		case dropped >= len(frozen):
			delta = delta[dropped-len(frozen):]
			frozen = nil
		default:
			frozen = frozen[dropped:]
		}
		s.Frozen = frozen
		s.Delta = delta
		if len(s.Delta) > 0 {
			s.Delta = append(s.Delta, item)
			return
		}
		s.Frozen = append(s.Frozen, item)
	})
}

// Notify appends a notice row. While a request streams the notice joins the
// delta so it stays in order below the streamed rows; once the delta is empty
// it is stored in the frozen transcript.
func (t *Threads) Notify(level NoticeKind, text string) {
	if text == "" {
		return
	}
	item := Item{Kind: KindNotice, Level: level, Text: text}
	t.store.Update(func(s *state) {
		if len(s.Delta) > 0 {
			s.Delta = append(cloneItems(s.Delta), item)
			return
		}
		s.Frozen = append(cloneItems(s.Frozen), item)
	})
}

// AppendError appends an error notice row.
func (t *Threads) AppendError(text string) {
	t.Notify(NoticeError, text)
}

// Snapshot returns a copy of the transcript rows: the frozen transcript
// followed by the in-flight delta. A delta assistant row that continues the
// frozen transcript's trailing assistant row is joined for callers that read
// the transcript as one logical conversation.
func (t *Threads) Snapshot() []Item {
	s := t.store.Get()
	items := cloneItems(s.Frozen)
	delta := s.Delta
	if len(items) > 0 && len(delta) > 0 &&
		items[len(items)-1].Kind == KindAssistant && delta[0].Kind == KindAssistant {
		items[len(items)-1].Text += delta[0].Text
		delta = delta[1:]
	}
	return append(items, delta...)
}

func cloneItems(items []Item) []Item {
	return append([]Item(nil), items...)
}

// Render implements ranch.Component. The frozen region renders in this
// scope; the delta region is retained so a delta, its fade clock, or a
// composer keystroke rebuilds only the delta.
func (t *Threads) Render() ranch.Element {
	clip := int(t.clip.Load())
	if clip <= 0 {
		t.extent.Store(0)
		t.follow.Pin()
		if t.offset.Get() != 0 {
			t.offset.Set(0)
		}
		// Inline draws one append-only list over the frozen rows plus the
		// in-flight delta. Both regions in one ListView share one extent and
		// offset, so a growing delta scrolls the frozen rows above the window
		// once and never repaints over them.
		return ranch.Box{
			Style:    ranch.BoxStyle{Flex: ranch.StyleFlexCol, Grow: 1, Shrink: 1},
			Children: []ranch.Element{ranch.Mount(t.inline)},
		}
	}
	t.follow.Follow(int(t.extent.Load()), t.frozenViewport())
	// The frozen region takes the rows the delta leaves over. Pin the root to
	// the clipped viewport so an unbounded measure cannot let the frozen list
	// grow past the screen while the delta is streaming.
	return ranch.Box{
		Style: ranch.BoxStyle{Flex: ranch.StyleFlexCol, Grow: 1, Shrink: 1, Height: clip},
		Children: []ranch.Element{
			ranch.Box{
				Style:    ranch.BoxStyle{Flex: ranch.StyleFlexCol, Grow: 1, Shrink: 1},
				Children: []ranch.Element{t.frozenList()},
			},
			ranch.Mount(t.delta),
		},
	}
}

// frozenList renders the committed transcript in the enclosing scope. ListView
// builds rows on demand from the frozen snapshot, so only rows near the
// viewport are built and painted.
func (t *Threads) frozenList() ranch.Element {
	items := ranch.UseEqual(t.store, func(s *state) []Item { return s.Frozen }, sameItems)
	expanded := ranch.Use(tuistate.View, func(s *tuistate.ViewState) bool { return s.ToolsExpanded })
	showReasoning := ranch.Use(tuistate.View, func(s *tuistate.ViewState) bool { return s.ShowReasoning })
	colors := uikit.UseColors()
	width := max(ranch.TerminalSize().Width, 1)
	syncDocs(&t.docs, &t.docsLen, len(items))
	row := func(i int) ranch.Element {
		if i < 0 || i >= len(items) {
			return nil
		}
		// The trailing row of the transcript skips its bottom pad when no
		// delta follows, so the shell's gap is the only blank before the
		// composer.
		last := i == len(items)-1 && !t.hasDelta()
		return t.frozenRows.Render(i, markdownAt(&t.docs, i), items[i], &colors, width, messages.Options{Expanded: expanded, ShowReasoning: showReasoning}, last)
	}
	list := ranch.ListView{
		Offset: t.offset,
		Count:  len(items),
		Order:  ranch.OrderDesc,
		Row:    row,
	}
	viewport := t.frozenViewport()
	if int(t.clip.Load()) > 0 {
		extent, cached := t.cachedExtent(len(items), width)
		if !cached {
			// The first frame for a row list measures every row once; later
			// frames sum the memoized heights and skip the measure pass.
			extent, _ = list.ScrollExtent(ranch.Size{Width: width, Height: viewport}, ranch.Env{})
		}
		t.extent.Store(int64(extent))
		t.follow.Follow(extent, viewport)
	} else {
		// Inline drawing lays every row out, so build the memoized rows here
		// once per frozen change to register each markdown renderer's document
		// store as a dependency of this scope.
		for i := range items {
			row(i)
		}
	}
	return list
}

// hasDelta reports whether a streaming region is present, which decides
// whether the trailing frozen row keeps its bottom pad.
func (t *Threads) hasDelta() bool {
	return len(t.store.Get().Delta) > 0
}

// cachedExtent reports the frozen list extent from the memoized row heights.
// It reports ok false when any row was never built, so the caller falls back
// to a real measure.
func (t *Threads) cachedExtent(count, width int) (extent int, ok bool) {
	for i := 0; i < count; i++ {
		row := t.frozenRows.Get(i)
		if row == nil {
			return 0, false
		}
		height := row.MeasureHeight(width)
		if height == 0 {
			return 0, false
		}
		extent += height
	}
	return extent, true
}

// deltaPane renders the in-flight delta rows as an append-only column. It runs
// in its own retained scope, so a delta or the fade clock rebuilds only this
// region; the frozen list stays clean because its selector compares the
// frozen backing array.
type deltaPane struct {
	threads *Threads
}

// Render implements ranch.Component.
func (p *deltaPane) Render() ranch.Element {
	t := p.threads
	items := ranch.UseEqual(t.store, func(s *state) []Item { return s.Delta }, sameItems)
	expanded := ranch.Use(tuistate.View, func(s *tuistate.ViewState) bool { return s.ToolsExpanded })
	showReasoning := ranch.Use(tuistate.View, func(s *tuistate.ViewState) bool { return s.ShowReasoning })
	colors := uikit.UseColors()
	width := max(ranch.TerminalSize().Width, 1)
	// The clock worker publishes the time each fade frame reads, so this scope
	// redraws only while a row settles and never from a time.Now in Render.
	now := ranch.Use(t.clock, func(v *int64) int64 { return *v })
	live := t.liveTimes()
	clip := int(t.clip.Load())
	el, height := t.renderDelta(items, &colors, width, now, live, expanded, showReasoning, clip)
	t.deltaHeight.Store(int64(height))
	if clip > 0 {
		t.follow.Follow(int(t.extent.Load()), t.frozenViewport())
	}
	return el
}

// renderDelta builds the append-only delta region from the in-flight rows and
// reports its height so the frozen list gets the rows the delta leaves over.
// Rows are memoized by the delta renderer and each cached row reports its
// measured height, so the height is a sum of known row heights without
// re-measuring the element tree in Render.
func (t *Threads) renderDelta(items []Item, colors *uikit.Colors, width int, now int64, live map[int]int64, expanded, showReasoning bool, clip int) (el ranch.Element, height int) {
	syncDocs(&t.deltaDocs, &t.deltaDocsLen, len(items))
	if len(items) == 0 {
		t.deltaRows.Reset()
		return nil, 0
	}
	children := make([]ranch.Element, 0, len(items))
	for i, item := range items {
		sinceMs, streaming := int64(0), false
		if at, ok := live[i]; ok {
			sinceMs, streaming = now-at, true
		}
		row := t.deltaRows.Render(i, markdownAt(&t.deltaDocs, i), item, colors, width, messages.Options{
			Expanded:      expanded,
			ShowReasoning: showReasoning,
			SinceMs:       sinceMs,
			Streaming:     streaming,
		}, i == len(items)-1)
		if row == nil {
			continue
		}
		children = append(children, row)
	}
	if len(children) == 0 {
		return nil, 0
	}
	el = ranch.Box{
		Style:    ranch.BoxStyle{Flex: ranch.StyleFlexCol},
		Children: children,
	}
	if clip > 0 {
		height = t.deltaHeightOf(items, width, clip)
	}
	return el, height
}

// deltaHeightOf sums the memoized delta row heights, measuring only rows whose
// height is not yet known for this width.
func (t *Threads) deltaHeightOf(items []Item, width, clip int) int {
	height := 0
	for i := range items {
		row := t.deltaRows.Get(i)
		if row == nil {
			continue
		}
		rowHeight := row.MeasureHeight(width)
		if rowHeight <= 0 {
			continue
		}
		height += rowHeight
		if height >= clip {
			return clip
		}
	}
	return min(height, clip)
}

// markdownAt returns the row's markdown renderer, creating it on first paint.
func markdownAt(docs *[]*components.Markdown, i int) *components.Markdown {
	for len(*docs) <= i {
		*docs = append(*docs, nil)
	}
	if (*docs)[i] == nil {
		(*docs)[i] = &components.Markdown{}
	}
	return (*docs)[i]
}

// syncDocs trims the row renderers when the row count changes and drops the
// renderers of rows that fell out of docRetain.
func syncDocs(docs *[]*components.Markdown, last *int, count int) {
	if *last == count {
		return
	}
	*last = count
	if len(*docs) > count {
		clear((*docs)[count:])
		*docs = (*docs)[:count]
	}
	if base := max(count-docRetain, 0); base > 0 && len(*docs) > base {
		clear((*docs)[:base])
	}
}
