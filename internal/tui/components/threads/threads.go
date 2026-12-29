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

// cacheEdit describes how the published row list changed structurally since
// the previous value, so the render goroutine can realign its row caches
// without touching them from the writer's goroutine.
type cacheEdit struct {
	Epoch uint64
	Shift int
	Reset bool
}

// state holds the transcript as one append-only row list. Rows is replaced,
// never mutated in place, so a selector can compare slices by backing array in
// O(1).
type state struct {
	Rows []Item
	Edit cacheEdit
}

// sameItems compares two published slices by backing array. Every update
// assigns a fresh slice, so an unchanged list keeps the same backing array and
// its scopes stay clean while nothing changed.
func sameItems(a, b []Item) bool {
	if len(a) != len(b) {
		return false
	}
	return len(a) == 0 || &a[0] == &b[0]
}

// Threads is the transcript pane. Its rows render through a ListView builder
// in the enclosing scope, so only rows in the viewport are built and painted.
// docs holds one markdown renderer per row, owned by the render goroutine so a
// row's document and prefix cache survive across frames; because a row never
// moves between regions, it keeps its renderer across commit and commit never
// changes the transcript's height.
type Threads struct {
	store  *ranch.Store[state]
	inline *inlinePane
	docs   []*components.Markdown
	offset *ranch.Store[int]
	follow *components.Follower
	clip   atomic.Int64
	extent atomic.Int64
	// clock ticks while a markdown row settles so the frame redraws the fade.
	clock *ranch.Store[int64]
	live  *ranch.Store[liveState]
	// rows memoizes row elements and measured heights, so re-measuring an
	// unchanged row is a lookup rather than a rebuild.
	rows *messages.RowRenderer
	// reasoningStart is the unix millisecond the trailing reasoning row began
	// streaming, or zero when no reasoning row is open.
	reasoningStart atomic.Int64
	// docsLen is the row count the doc slice was last trimmed for.
	docsLen int
	// editSeen is the structural cache edit the row caches were last aligned
	// to. Only the render goroutine writes it.
	editSeen uint64
}

// inlinePane renders the whole transcript as one ListView for inline mode.
type inlinePane struct {
	threads *Threads
}

// Render implements ranch.Component.
func (p *inlinePane) Render() ranch.Element {
	t := p.threads
	t.applyEdit(t.store.Get().Edit)
	rows := ranch.UseEqual(t.store, func(s *state) []Item { return s.Rows }, sameItems)
	expanded := ranch.Use(tuistate.View, func(s *tuistate.ViewState) bool { return s.ToolsExpanded })
	showReasoning := ranch.Use(tuistate.View, func(s *tuistate.ViewState) bool { return s.ShowReasoning })
	colors := uikit.UseColors()
	width := max(ranch.TerminalSize().Width, 1)
	now := ranch.Use(t.clock, func(v *int64) int64 { return *v })
	live := t.liveTimes()
	row := func(i int) ranch.Element {
		if i < 0 || i >= len(rows) {
			return nil
		}
		sinceMs, streaming := int64(0), false
		if at, ok := live[i]; ok {
			sinceMs, streaming = now-at, true
		}
		return t.rows.Render(i, markdownAt(&t.docs, i), rows[i], &colors, width, messages.Options{
			Expanded:      expanded,
			ShowReasoning: showReasoning,
			SinceMs:       sinceMs,
			Streaming:     streaming,
		}, i == len(rows)-1)
	}
	// Inline draws every row, so build the memoized rows once per change to
	// register each markdown renderer's document store as a dependency of
	// this scope; the list itself paints them.
	for i := range rows {
		row(i)
	}
	return ranch.ListView{
		Offset: t.offset,
		Count:  len(rows),
		Order:  ranch.OrderDesc,
		Row:    row,
	}
}

// liveState records when each row last received stream text and whether the
// fade ticker is running.
type liveState struct {
	Times   map[int]int64
	Ticking bool
}

// New returns a transcript pane with the given initial rows.
func New(items ...Item) *Threads {
	offset := ranch.NewStore(0)
	threads := &Threads{
		store:  ranch.NewStore(state{Rows: append([]Item(nil), items...)}),
		offset: offset,
		follow: components.NewFollower(offset),
		clock:  ranch.NewStore(int64(0)),
		live:   ranch.NewStore(liveState{Times: make(map[int]int64)}),
		rows:   &messages.RowRenderer{},
	}
	threads.inline = &inlinePane{threads: threads}
	offset.Subscribe(func() {
		threads.follow.Follow(int(threads.extent.Load()), int(threads.clip.Load()))
	})
	return threads
}

// touch marks a row as freshly streamed and keeps the fade ticker running
// until every touched row has settled. Only the trailing streaming row fades:
// a row that already settled, or an earlier row the stream moved past, is
// dropped here so its cached element keeps painting without a per-tick
// rebuild.
func (t *Threads) touch(index int) {
	now := time.Now().UnixMilli()
	start := false
	last := len(t.store.Get().Rows) - 1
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

// SetItems replaces the transcript rows and drops any in-flight fade. The
// renderer cache is reset on the next frame, because a replay can replace the
// rows with the same count but different content.
func (t *Threads) SetItems(items []Item) {
	t.resetLive()
	t.reasoningStart.Store(0)
	t.store.Update(func(s *state) {
		s.Rows = append([]Item(nil), items...)
		s.Edit = cacheEdit{Epoch: s.Edit.Epoch + 1, Reset: true}
	})
}

// Append adds one row to the transcript. Locally stored rows such as errors
// and offline prompts go here; streamed request rows go through StartTurn and
// the delta updates instead.
func (t *Threads) Append(item Item) {
	t.store.Update(func(s *state) {
		s.Rows = append(cloneItems(s.Rows), item)
	})
}

// StartTurn appends the user's prompt row.
func (t *Threads) StartTurn(text string) {
	t.Append(Item{Kind: KindUser, Text: text})
}

// Commit ends a turn. The rows already sit in the transcript, so this only
// drops the streaming state; the transcript height and the row's markdown
// renderer stay put.
func (t *Threads) Commit() {
	t.reasoningStart.Store(0)
	t.resetLive()
}

// AppendText adds streaming assistant text, extending the trailing assistant
// row when one is already last. Rows are copied before they change so a
// Snapshot taken on another goroutine keeps reading the older backing array.
func (t *Threads) AppendText(delta string) {
	if delta == "" {
		return
	}
	t.FinishReasoning()
	touched := -1
	t.store.Update(func(s *state) {
		items := cloneItems(s.Rows)
		if n := len(items); n > 0 && items[n-1].Kind == KindAssistant {
			items[n-1].Text += delta
			touched = n - 1
			s.Rows = items
			return
		}
		items = append(items, Item{Kind: KindAssistant, Text: delta})
		touched = len(items) - 1
		s.Rows = items
	})
	t.touch(touched)
}

// AppendReasoning adds streaming reasoning text, extending the trailing
// reasoning row when one is already last.
func (t *Threads) AppendReasoning(delta string) {
	if delta == "" {
		return
	}
	touched := -1
	started := false
	t.store.Update(func(s *state) {
		items := cloneItems(s.Rows)
		if n := len(items); n > 0 && items[n-1].Kind == KindReasoning {
			items[n-1].Text += delta
			touched = n - 1
			s.Rows = items
			return
		}
		items = append(items, Item{Kind: KindReasoning, Text: delta})
		touched = len(items) - 1
		started = true
		s.Rows = items
	})
	if started {
		t.reasoningStart.Store(time.Now().UnixMilli())
	}
	t.touch(touched)
}

// FinishReasoning stamps the elapsed streaming time on the trailing reasoning
// row and closes the reasoning clock, so a settled row can show its summary.
func (t *Threads) FinishReasoning() {
	start := t.reasoningStart.Swap(0)
	if start == 0 {
		return
	}
	elapsed := max(time.Now().UnixMilli()-start, 0)
	t.store.Update(func(s *state) {
		items := cloneItems(s.Rows)
		for i := len(items) - 1; i >= 0; i-- {
			if items[i].Kind == KindReasoning {
				items[i].DurationMs = elapsed
				s.Rows = items
				return
			}
		}
	})
}

// StartTool appends a tool row for a call that just started.
func (t *Threads) StartTool(name, args string) {
	t.FinishReasoning()
	t.Append(Item{Kind: KindTool, Name: name, Args: args, Running: true})
}

// FinishTool updates the latest matching tool row with its result or error.
func (t *Threads) FinishTool(name, result, errText string) {
	text := result
	if errText != "" {
		text = errText
	}
	t.store.Update(func(s *state) {
		items := cloneItems(s.Rows)
		for i := len(items) - 1; i >= 0; i-- {
			if items[i].Kind != KindTool || items[i].Name != name {
				continue
			}
			items[i].Text = text
			items[i].Running = false
			items[i].Failed = errText != ""
			s.Rows = items
			return
		}
		items = append(items, Item{Kind: KindTool, Name: name, Text: text, Failed: errText != ""})
		s.Rows = items
	})
}

// Compact drops the leading rows a compaction superseded and appends its
// summary row. The row caches shift with the rows so a surviving row keeps its
// markdown renderer and measured element.
func (t *Threads) Compact(dropped int, tokensBefore, tokensAfter int64, summary string) {
	if dropped < 0 {
		dropped = 0
	}
	item := Item{Kind: KindCompaction, TokensBefore: tokensBefore, TokensAfter: tokensAfter, Text: summary}
	t.resetLive()
	t.store.Update(func(s *state) {
		if dropped > len(s.Rows) {
			dropped = len(s.Rows)
		}
		s.Rows = append(append([]Item(nil), s.Rows[dropped:]...), item)
		edit := cacheEdit{Epoch: s.Edit.Epoch + 1}
		if !s.Edit.Reset {
			edit.Shift = s.Edit.Shift + dropped
		}
		s.Edit = edit
	})
}

// applyEdit aligns the render goroutine's row caches with a structural change
// the writer published: a replay resets them, compaction shifts them down by
// the number of leading rows it dropped.
func (t *Threads) applyEdit(edit cacheEdit) {
	if edit.Epoch == t.editSeen {
		return
	}
	t.editSeen = edit.Epoch
	if edit.Reset {
		clear(t.docs)
		t.docs = t.docs[:0]
		t.docsLen = 0
		t.rows.Reset()
		return
	}
	t.shiftCaches(edit.Shift)
}

// shiftCaches drops the leading row markdown renderers and row elements so a
// surviving row keeps the renderer and measured height it already had.
func (t *Threads) shiftCaches(n int) {
	t.rows.Shift(n)
	if n <= 0 {
		return
	}
	t.docsLen = 0
	if n >= len(t.docs) {
		t.docs = t.docs[:0]
		return
	}
	copy(t.docs, t.docs[n:])
	clear(t.docs[len(t.docs)-n:])
	t.docs = t.docs[:len(t.docs)-n]
}

// Notify appends a notice row.
func (t *Threads) Notify(level NoticeKind, text string) {
	if text == "" {
		return
	}
	t.Append(Item{Kind: KindNotice, Level: level, Text: text})
}

// AppendError appends an error notice row.
func (t *Threads) AppendError(text string) {
	t.Notify(NoticeError, text)
}

// Snapshot returns a copy of the transcript rows.
func (t *Threads) Snapshot() []Item {
	return cloneItems(t.store.Get().Rows)
}

func cloneItems(items []Item) []Item {
	return append([]Item(nil), items...)
}

// Render implements ranch.Component. Fullscreen renders one ListView clipped
// to the viewport; inline renders the same rows through a retained pane.
func (t *Threads) Render() ranch.Element {
	clip := int(t.clip.Load())
	if clip <= 0 {
		t.extent.Store(0)
		t.follow.Pin()
		if t.offset.Get() != 0 {
			t.offset.Set(0)
		}
		return ranch.Box{
			Style:    ranch.BoxStyle{Flex: ranch.StyleFlexCol, Grow: 1, Shrink: 1},
			Children: []ranch.Element{ranch.Mount(t.inline)},
		}
	}
	t.follow.Follow(int(t.extent.Load()), clip)
	return ranch.Box{
		Style: ranch.BoxStyle{
			Flex:   ranch.StyleFlexCol,
			Grow:   1,
			Shrink: 1,
			Height: clip,
		},
		Children: []ranch.Element{t.rowList()},
	}
}

// rowList renders the transcript in the enclosing scope. ListView builds rows
// on demand from the row snapshot, so only rows near the viewport are built
// and painted.
func (t *Threads) rowList() ranch.Element {
	t.applyEdit(t.store.Get().Edit)
	rows := ranch.UseEqual(t.store, func(s *state) []Item { return s.Rows }, sameItems)
	expanded := ranch.Use(tuistate.View, func(s *tuistate.ViewState) bool { return s.ToolsExpanded })
	showReasoning := ranch.Use(tuistate.View, func(s *tuistate.ViewState) bool { return s.ShowReasoning })
	colors := uikit.UseColors()
	width := max(ranch.TerminalSize().Width, 1)
	now := ranch.Use(t.clock, func(v *int64) int64 { return *v })
	live := t.liveTimes()
	syncDocs(&t.docs, &t.docsLen, len(rows))
	row := func(i int) ranch.Element {
		if i < 0 || i >= len(rows) {
			return nil
		}
		sinceMs, streaming := int64(0), false
		if at, ok := live[i]; ok {
			sinceMs, streaming = now-at, true
		}
		return t.rows.Render(i, markdownAt(&t.docs, i), rows[i], &colors, width, messages.Options{
			Expanded:      expanded,
			ShowReasoning: showReasoning,
			SinceMs:       sinceMs,
			Streaming:     streaming,
		}, i == len(rows)-1)
	}
	list := ranch.ListView{
		Offset: t.offset,
		Count:  len(rows),
		Order:  ranch.OrderDesc,
		Row:    row,
	}
	clip := max(int(t.clip.Load()), 0)
	extent, cached := t.cachedExtent(len(rows), width)
	if !cached {
		// The first frame for a row list measures every row once; later
		// frames sum the memoized heights and skip the measure pass.
		extent, _ = list.ScrollExtent(ranch.Size{Width: width, Height: clip}, ranch.Env{})
	}
	t.extent.Store(int64(extent))
	t.follow.Follow(extent, clip)
	return list
}

// cachedExtent reports the list extent from the memoized row heights. It
// reports ok false when any row was never built, so the caller falls back to a
// real measure.
func (t *Threads) cachedExtent(count, width int) (extent int, ok bool) {
	for i := 0; i < count; i++ {
		row := t.rows.Get(i)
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
