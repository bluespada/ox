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

// docRetain bounds the trailing rows that keep a built markdown renderer and
// row element. Rows older than the window are rendered as lazy rows carrying
// only their memoized height, so memory tracks the transcript length through
// one int per row, never through rendered documents.

// docRetain bounds the trailing rows that keep a built markdown renderer and
// row element. Older rows render from their memoized height, so memory tracks
// the transcript length through one int per row, never through rendered docs.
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

// Call and CallGroup are the grouped tool call model of the messages package.
type Call = messages.Call

type CallGroup = messages.CallGroup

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
// A row's markdown renderer and built element live in a frame-scoped cache:
// a row that no longer renders drops them, and the transcript keeps only a
// memoized height per row.
type Threads struct {
	store  *ranch.Store[state]
	inline *inlinePane
	offset *ranch.Store[int]
	follow *components.Follower
	clip   atomic.Int64
	extent atomic.Int64
	// termHeight records the terminal height seen during Render, since
	// TerminalSize is zero outside a frame.
	termHeight atomic.Int64
	// clock ticks while a markdown row settles so the frame redraws the fade.
	clock *ranch.Store[int64]
	live  *ranch.Store[liveState]
	// rows memoizes row elements and measured heights, so re-measuring an
	// unchanged row is a lookup rather than a rebuild.
	rows *messages.RowRenderer
	// reasoningStart is the unix millisecond the trailing reasoning row began
	// streaming, or zero when no reasoning row is open.
	reasoningStart atomic.Int64
	// docs holds one markdown renderer per row index, created on demand and
	// dropped once the row falls outside the retained window or stops drawing
	// markdown.
	docs []*components.Markdown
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
	return p.threads.rowListInline()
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

// Viewport reports the rows the transcript is clipped to.
func (t *Threads) Viewport() int {
	return int(t.clip.Load())
}

// Offset reports the transcript scroll offset.
func (t *Threads) Offset() int {
	return t.offset.Get()
}

// Overflows reports whether the whole transcript is taller than the terminal,
// so toggling tools or reasoning can leave row heights stale. Content that
// fits the terminal redraws from the store update alone.
func (t *Threads) Overflows() bool {
	return int(t.extent.Load()) > int(t.termHeight.Load())
}

// SetItems replaces the transcript rows and drops any in-flight fade. The
// renderer cache is reset on the next frame, because a replay can replace the
// rows with the same count but different content.
func (t *Threads) SetItems(items []Item) {
	t.resetLive()
	t.reasoningStart.Store(0)
	t.setRows(func(s *state) []Item {
		return append([]Item(nil), items...)
	}, func(s *state) cacheEdit {
		return cacheEdit{Epoch: s.Edit.Epoch + 1, Reset: true}
	})
}

// setRows is the only writer of state.Rows. It publishes a fresh slice every
// time, which is what lets sameItems compare by backing array, and keeps any
// reader of an older state on its own array.
func (t *Threads) setRows(rows func(*state) []Item, edit func(*state) cacheEdit) {
	t.store.Update(func(s *state) {
		s.Rows = rows(s)
		if edit != nil {
			s.Edit = edit(s)
		}
	})
}

// Append adds one row to the transcript. Locally stored rows such as errors
// and offline prompts go here; streamed request rows go through StartTurn and
// the delta updates instead.
func (t *Threads) Append(item Item) {
	t.setRows(func(s *state) []Item {
		return append(cloneItems(s.Rows), item)
	}, nil)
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
	t.setRows(func(s *state) []Item {
		items := cloneItems(s.Rows)
		if n := len(items); n > 0 && items[n-1].Kind == KindAssistant {
			items[n-1].Text += delta
			touched = n - 1
			return items
		}
		touched = len(items)
		return append(items, Item{Kind: KindAssistant, Text: delta})
	}, nil)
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
	t.setRows(func(s *state) []Item {
		items := cloneItems(s.Rows)
		if n := len(items); n > 0 && items[n-1].Kind == KindReasoning {
			items[n-1].Text += delta
			touched = n - 1
			return items
		}
		touched = len(items)
		started = true
		return append(items, Item{Kind: KindReasoning, Text: delta})
	}, nil)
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
	t.setRows(func(s *state) []Item {
		items := cloneItems(s.Rows)
		for i := len(items) - 1; i >= 0; i-- {
			if items[i].Kind == KindReasoning {
				items[i].DurationMs = elapsed
				return items
			}
		}
		return items
	}, nil)
}

// StartTool appends a tool row for a call that just started.
func (t *Threads) StartTool(name, args string) {
	t.FinishReasoning()
	t.Append(Item{Kind: KindTool, Name: name, Args: args, Running: true})
}

// FinishTool updates the latest matching tool row with its result or error.
func (t *Threads) FinishTool(name, result, errText string, durationMs int64) {
	text := result
	if errText != "" {
		text = errText
	}
	t.setRows(func(s *state) []Item {
		items := cloneItems(s.Rows)
		for i := len(items) - 1; i >= 0; i-- {
			if items[i].Kind != KindTool || items[i].Name != name {
				continue
			}
			items[i].Text = text
			items[i].Running = false
			items[i].Failed = errText != ""
			items[i].DurationMs = durationMs
			return items
		}
		return append(items, Item{Kind: KindTool, Name: name, Text: text, Failed: errText != "", DurationMs: durationMs})
	}, nil)
}

// StartCall adds a nested tool call to the trailing tool row, turning a plain
// row into a group. A group keeps the outer call as its first member, so the
// row's own name and arguments stay readable.
func (t *Threads) StartCall(name, args string) {
	t.setRows(func(s *state) []Item {
		items := cloneItems(s.Rows)
		if n := len(items); n > 0 && items[n-1].Kind == KindTool {
			row := &items[n-1]
			row.Calls = appendCall(row.Calls, callOf(*row), Call{Name: name, Args: args, Running: true})
			row.Running = true
			return items
		}
		return append(items, Item{Kind: KindTool, Name: name, Args: args, Running: true})
	}, nil)
}

// FinishCall records a nested call's result on the trailing tool row.
func (t *Threads) FinishCall(name, result, errText string, durationMs int64) {
	text := result
	if errText != "" {
		text = errText
	}
	t.setRows(func(s *state) []Item {
		items := cloneItems(s.Rows)
		for i := len(items) - 1; i >= 0; i-- {
			if items[i].Kind != KindTool || items[i].Calls == nil {
				continue
			}
			if calls, ok := finishCall(items[i].Calls, name, text, errText != "", durationMs); ok {
				items[i].Calls = calls
				items[i].Running = anyRunning(calls)
				return items
			}
		}
		return items
	}, nil)
}

// CancelCall marks a nested call canceled on the trailing tool row.
func (t *Threads) CancelCall(name string) {
	t.setRows(func(s *state) []Item {
		items := cloneItems(s.Rows)
		for i := len(items) - 1; i >= 0; i-- {
			if items[i].Kind != KindTool || items[i].Calls == nil {
				continue
			}
			if calls, ok := cancelCall(items[i].Calls, name); ok {
				items[i].Calls = calls
				items[i].Running = anyRunning(calls)
				return items
			}
		}
		return items
	}, nil)
}

// callOf reads a plain tool row as the first member of a group.
func callOf(item Item) Call {
	return Call{Name: item.Name, Args: item.Args, Text: item.Text, Running: item.Running, Failed: item.Failed, Canceled: item.Canceled, DurationMs: item.DurationMs}
}

// appendCall publishes a fresh group with call appended, so a changed row never
// shares a group pointer with the previous one.
func appendCall(group *CallGroup, first, call Call) *CallGroup {
	calls := make([]Call, 0, len(groupCalls(group))+2)
	if group == nil {
		calls = append(calls, first)
	} else {
		calls = append(calls, group.Calls...)
	}
	return &CallGroup{Calls: append(calls, call)}
}

func groupCalls(group *CallGroup) []Call {
	if group == nil {
		return nil
	}
	return group.Calls
}

// finishCall stamps result onto the latest running call named name.
func finishCall(group *CallGroup, name, text string, failed bool, durationMs int64) (*CallGroup, bool) {
	for i := len(group.Calls) - 1; i >= 0; i-- {
		if group.Calls[i].Name != name || !group.Calls[i].Running {
			continue
		}
		calls := append([]Call(nil), group.Calls...)
		calls[i].Text = text
		calls[i].Running = false
		calls[i].Failed = failed
		calls[i].DurationMs = durationMs
		return &CallGroup{Calls: calls}, true
	}
	return group, false
}

// cancelCall marks the latest running call named name canceled.
func cancelCall(group *CallGroup, name string) (*CallGroup, bool) {
	for i := len(group.Calls) - 1; i >= 0; i-- {
		if group.Calls[i].Name != name || !group.Calls[i].Running {
			continue
		}
		calls := append([]Call(nil), group.Calls...)
		calls[i].Running = false
		calls[i].Canceled = true
		return &CallGroup{Calls: calls}, true
	}
	return group, false
}

func anyRunning(group *CallGroup) bool {
	for _, call := range group.Calls {
		if call.Running {
			return true
		}
	}
	return false
}

// CancelTool updates the latest matching running tool row to canceled, so its
// glyph stops pulsing and the row reads as canceled rather than failed. It
// leaves the row untouched when no matching running row exists.
func (t *Threads) CancelTool(name string) {
	t.setRows(func(s *state) []Item {
		items := cloneItems(s.Rows)
		for i := len(items) - 1; i >= 0; i-- {
			if items[i].Kind != KindTool || items[i].Name != name || !items[i].Running {
				continue
			}
			items[i].Running = false
			items[i].Canceled = true
			return items
		}
		return items
	}, nil)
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
	t.setRows(func(s *state) []Item {
		if dropped > len(s.Rows) {
			dropped = len(s.Rows)
		}
		return append(append([]Item(nil), s.Rows[dropped:]...), item)
	}, func(s *state) cacheEdit {
		edit := cacheEdit{Epoch: s.Edit.Epoch + 1}
		if !s.Edit.Reset {
			edit.Shift = s.Edit.Shift + dropped
		}
		return edit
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
		releaseDocs(t.docs)
		clear(t.docs)
		t.docs = t.docs[:0]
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
	if n >= len(t.docs) {
		releaseDocs(t.docs)
		t.docs = t.docs[:0]
		return
	}
	releaseDocs(t.docs[:n])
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
	v := t.transcript()
	syncDocs(&t.docs, t.retainedFrom(&v), len(v.rows))
	t.rows.Trim(len(v.rows), docRetain)
	list := t.listElement(&v, t.retainedFrom(&v))
	clip := max(int(t.clip.Load()), 0)
	extent := t.extentFor(&v, list.ScrollExtent)
	t.extent.Store(int64(extent))
	t.follow.Follow(extent, clip)
	return list
}

// rowListInline renders the transcript for inline mode. There is no clip, so
// the engine lays every row out in order; rowList uses the retained window
// and the ListView lays out rows the same way.
func (t *Threads) rowListInline() ranch.Element {
	v := t.transcript()
	syncDocs(&t.docs, t.retainedFrom(&v), len(v.rows))
	t.rows.Trim(len(v.rows), docRetain)
	list := t.listElement(&v, t.retainedFrom(&v))
	extent := t.extentFor(&v, list.ScrollExtent)
	t.extent.Store(int64(extent))
	t.termHeight.Store(int64(ranch.TerminalSize().Height))
	// Register the retained rows' markdown document stores as dependencies of
	// the inline scope, so a worker publishing a snapshot wakes the frame.
	for i := t.retainedFrom(&v); i < len(v.rows); i++ {
		list.Row(i)
	}
	return list
}

// transcript snapshots everything a transcript row's render depends on. It
// also applies any structural edit the writer published so the row caches are
// aligned before rows render.
func (t *Threads) transcript() transcript {
	t.termHeight.Store(int64(ranch.TerminalSize().Height))
	t.applyEdit(t.store.Get().Edit)
	rows := ranch.UseEqual(t.store, func(s *state) []Item { return s.Rows }, sameItems)
	colors := uikit.UseColors()
	return transcript{
		rows:          rows,
		colors:        colors,
		width:         max(ranch.TerminalSize().Width, 1),
		expanded:      ranch.Use(tuistate.View, func(s *tuistate.ViewState) bool { return s.ToolsExpanded }),
		showReasoning: ranch.Use(tuistate.View, func(s *tuistate.ViewState) bool { return s.ShowReasoning }),
		live:          t.liveTimes(),
		now:           ranch.Use(t.clock, func(v *int64) int64 { return *v }),
	}
}

// transcript is the per-frame snapshot a transcript row renders from.
type transcript struct {
	rows          []Item
	colors        uikit.Colors
	width         int
	expanded      bool
	showReasoning bool
	live          map[int]int64
	now           int64
}

// retainedFrom is the first row index that keeps a built element: only the
// trailing docRetain rows do. Older rows render lazily from their memoized
// heights.
func (t *Threads) retainedFrom(v *transcript) int {
	return max(len(v.rows)-docRetain, 0)
}

// opts builds the render options for row i.
func (v *transcript) opts(i int) messages.Options {
	sinceMs, streaming := int64(0), false
	if at, ok := v.live[i]; ok {
		sinceMs, streaming = v.now-at, true
	}
	return messages.Options{
		Expanded:      v.expanded,
		ShowReasoning: v.showReasoning,
		SinceMs:       sinceMs,
		Streaming:     streaming,
	}
}

// listElement builds the ListView over the transcript snapshot. Rows at or
// past retainedFrom keep a built element; older rows render lazily when their
// height is memoized, else transiently (balanced, but not retained).
func (t *Threads) listElement(v *transcript, retainedFrom int) ranch.ListView {
	return ranch.ListView{
		Offset: t.offset,
		Count:  len(v.rows),
		Order:  ranch.OrderDesc,
		Row: func(i int) ranch.Element {
			if i < 0 || i >= len(v.rows) {
				return nil
			}
			opt := v.opts(i)
			last := i == len(v.rows)-1
			if i >= retainedFrom {
				return t.rows.Render(i, markdownAt(&t.docs, i, v.rows[i], opt), v.rows[i], &v.colors, v.width, opt, last)
			}
			return t.rows.Lazy(i, nil, v.rows[i], &v.colors, v.width, opt, last)
		},
	}
}

// extentFor reports the transcript extent at width. It sums the memoized
// row heights when every row has one; otherwise it falls back to the list's
// own measure, which builds any unmeasured row transiently.
func (t *Threads) extentFor(v *transcript, measure func(ranch.Size, ranch.Env) (int, int)) int {
	if extent, ok := t.memoExtent(v); ok {
		return extent
	}
	clip := max(int(t.clip.Load()), 0)
	extent, _ := measure(ranch.Size{Width: v.width, Height: clip}, ranch.Env{})
	return extent
}

// memoExtent reports the transcript extent from the height memo, ok false when
// any row has no memoized height under its current key.
func (t *Threads) memoExtent(v *transcript) (int, bool) {
	extent := 0
	for i := range v.rows {
		last := i == len(v.rows)-1
		opt := v.opts(i)
		height, ok := t.rows.Height(i, &v.colors, v.rows[i], v.width, opt, last)
		if !ok {
			return 0, false
		}
		extent += height
	}
	return extent, true
}

// syncDocs trims the row renderers to the retained window: renderers below
// retainedFrom and past the row count are dropped, so an old row never pins
// its rendered document.
func syncDocs(docs *[]*components.Markdown, retainedFrom, count int) {
	if len(*docs) > count {
		clear((*docs)[count:])
		*docs = (*docs)[:count]
	}
	if retainedFrom > 0 && len(*docs) > retainedFrom {
		clear((*docs)[:retainedFrom])
	}
}

// releaseDocs is intentionally a no-op for kit v0.0.11: Markdown.Release
// dereferences its inline renderer (sync.r) unconditionally, but a doc
// rendered inside a frame goes through the worker path and sync.r stays
// nil, so Release panics on used docs too, not just unused ones. There is
// no exported way to tell whether sync.r was ever initialized. Dropping
// the pointer is enough: the doc and its caches become garbage once the
// caller clears the slice. Re-enableRelease after the kit guards sync.r.
func releaseDocs(docs []*components.Markdown) {
	_ = docs
}

// markdownAt returns the row's markdown renderer, creating it on first paint.
// A row that no longer draws markdown drops its renderer, so a collapsed
// reasoning or compaction row does not retain its rendered document.
func markdownAt(docs *[]*components.Markdown, i int, item Item, opt messages.Options) *components.Markdown {
	if !messages.UsesMarkdown(item, opt) {
		if i < len(*docs) {
			(*docs)[i] = nil
		}
		return nil
	}
	for len(*docs) <= i {
		*docs = append(*docs, nil)
	}
	if (*docs)[i] == nil {
		(*docs)[i] = &components.Markdown{}
	}
	return (*docs)[i]
}
