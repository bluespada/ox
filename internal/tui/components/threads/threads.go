// Package threads renders the conversation transcript.
package threads

import (
	"sync/atomic"
	"time"

	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"
	"github.com/bluespada/ranch-ui-kit/components"

	tuistate "github.com/bluespada/ox/internal/tui/state"
)

// markdownSpeed is the runes per second the opacity window spreads over, so
// the newest runes fade in across DefaultWindow runes of stream time.
const markdownSpeed = 120

// docRetain is how many trailing rows keep their markdown renderer. Older docs
// are dropped so a long transcript does not hold renderers for rows the list
// clipped away.
const docRetain = 256

// Kind selects how one transcript row renders.
type Kind uint8

const (
	// KindUser is a user message.
	KindUser Kind = iota
	// KindAssistant is an assistant message rendered as markdown.
	KindAssistant
	// KindTool is one tool call row.
	KindTool
	// KindReasoning is assistant reasoning rendered as muted markdown.
	KindReasoning
)

// Item is one transcript row.
type Item struct {
	Kind Kind
	Name string
	Text string
	// Args holds a tool row's call arguments as received when the call
	// started; Text holds its result once Finished.
	Args string
	// Running marks a tool row whose call has not finished yet, so its glyph
	// keeps pulsing until the result arrives.
	Running bool
	// Failed marks a tool row whose call ended with an error.
	Failed bool
	// DurationMs is how long a finished reasoning row streamed, shown in the
	// collapsed "Thought for Ns" summary.
	DurationMs int64
}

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
// builder in a retained scope, so only rows in the viewport are built and
// painted and a delta never rebuilds them. The in-flight delta rows render as
// an append-only column below the frozen region. docs holds one markdown
// renderer per frozen row and deltaDocs one per delta row, both owned by the
// render goroutine so a row's document and prefix cache survive across frames.
type Threads struct {
	store     *ranch.Store[state]
	frozen    *frozenPane
	delta     *deltaPane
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
	// reasoningStart is the unix millisecond the trailing reasoning row began
	// streaming, or zero when no reasoning row is open.
	reasoningStart atomic.Int64
	// docsLen and deltaDocsLen are the row counts the doc slices were last
	// trimmed for.
	docsLen      int
	deltaDocsLen int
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
		store:  ranch.NewStore(state{Frozen: append([]Item(nil), items...)}),
		offset: offset,
		follow: components.NewFollower(offset),
		clock:  ranch.NewStore(int64(0)),
		live:   ranch.NewStore(liveState{Times: make(map[int]int64)}),
	}
	threads.frozen = &frozenPane{threads: threads}
	threads.delta = &deltaPane{threads: threads}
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
// until every touched row has settled.
func (t *Threads) touch(index int) {
	now := time.Now().UnixMilli()
	start := false
	t.live.Update(func(s *liveState) {
		next := make(map[int]int64, len(s.Times)+1)
		for index, at := range s.Times {
			next[index] = at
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
	settle := int64(components.DefaultWindow*1000/markdownSpeed + components.DefaultFrameMs)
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
		s.Frozen = append(frozen, s.Delta...)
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

// AppendError appends an assistant error notice. While a request streams the
// notice joins the delta so it stays in order below the streamed rows; once
// the delta is empty it is stored in the frozen transcript.
func (t *Threads) AppendError(text string) {
	if text == "" {
		return
	}
	item := Item{Kind: KindAssistant, Text: "error: " + text}
	t.store.Update(func(s *state) {
		if len(s.Delta) > 0 {
			s.Delta = append(cloneItems(s.Delta), item)
			return
		}
		s.Frozen = append(cloneItems(s.Frozen), item)
	})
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

// Render implements ranch.Component. Both regions are mounted in retained
// scopes of their own and this function only lays them out: it reads no
// transcript store, so a delta, its fade clock, or a composer keystroke never
// re-runs the other region's render.
func (t *Threads) Render() ranch.Element {
	clip := int(t.clip.Load())
	if clip <= 0 {
		t.extent.Store(0)
		t.follow.Pin()
		if t.offset.Get() != 0 {
			t.offset.Set(0)
		}
	} else {
		t.follow.Follow(int(t.extent.Load()), t.frozenViewport())
	}
	// The frozen region takes the rows the delta leaves over. Pin the root to
	// the clipped viewport so an unbounded measure cannot let the frozen list
	// grow past the screen while the delta is streaming.
	height := 0
	if clip > 0 {
		height = clip
	}
	return ranch.Box{
		Style: ranch.BoxStyle{Flex: ranch.StyleFlexCol, Grow: 1, Shrink: 1, Height: height},
		Children: []ranch.Element{
			ranch.Box{
				Style:    ranch.BoxStyle{Flex: ranch.StyleFlexCol, Grow: 1, Shrink: 1},
				Children: []ranch.Element{ranch.Mount(t.frozen)},
			},
			ranch.Mount(t.delta),
		},
	}
}

// frozenPane renders the committed transcript. It runs in a retained scope of
// its own, so a delta never rebuilds it.
type frozenPane struct {
	threads *Threads
}

// Render implements ranch.Component. ListView builds rows on demand from the
// frozen snapshot the scope read, so only rows near the viewport are built and
// painted.
func (p *frozenPane) Render() ranch.Element {
	t := p.threads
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
		el := renderFrozenRow(&t.docs, i, items[i], &colors, width, expanded, showReasoning)
		if el == nil {
			return nil
		}
		return ranch.Box{
			Style:    ranch.BoxStyle{Padding: ranch.Padding{Bottom: 1}},
			Children: []ranch.Element{el},
		}
	}
	list := ranch.ListView{
		Offset: t.offset,
		Count:  len(items),
		Order:  ranch.OrderDesc,
		Row:    row,
	}
	viewport := t.frozenViewport()
	if int(t.clip.Load()) > 0 {
		extent, _ := list.ScrollExtent(ranch.Size{Width: width, Height: viewport}, ranch.Env{})
		t.extent.Store(int64(extent))
		t.follow.Follow(extent, viewport)
	} else {
		// Inline drawing lays every row out, so build the rows here once per
		// frozen change to register each markdown renderer's document store as
		// a dependency of this scope.
		for i := range items {
			row(i)
		}
	}
	return list
}

// deltaPane renders the in-flight delta rows as an append-only column. It runs
// in its own retained scope, so a delta, the fade clock, or a composer
// keystroke rebuilds only this region and never the frozen list.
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
func (t *Threads) renderDelta(items []Item, colors *uikit.Colors, width int, now int64, live map[int]int64, expanded, showReasoning bool, clip int) (ranch.Element, int) {
	syncDocs(&t.deltaDocs, &t.deltaDocsLen, len(items))
	if len(items) == 0 {
		return nil, 0
	}
	children := make([]ranch.Element, 0, len(items))
	for i, item := range items {
		sinceMs, streaming := int64(0), false
		if at, ok := live[i]; ok {
			sinceMs, streaming = now-at, true
		}
		row := renderDeltaRow(&t.deltaDocs, i, item, colors, width, sinceMs, streaming, expanded, showReasoning)
		if row == nil {
			continue
		}
		children = append(children, ranch.Box{
			Style:    ranch.BoxStyle{Padding: ranch.Padding{Bottom: 1}},
			Children: []ranch.Element{row},
		})
	}
	if len(children) == 0 {
		return nil, 0
	}
	el := ranch.Box{
		Style:    ranch.BoxStyle{Flex: ranch.StyleFlexCol},
		Children: children,
	}
	height := 0
	if clip > 0 {
		height = el.Measure(ranch.Constraints{MaxWidth: width, MaxHeight: clip}).Height
	}
	return el, height
}

func renderFrozenRow(docs *[]*components.Markdown, i int, item Item, colors *uikit.Colors, width int, expanded, showReasoning bool) ranch.Element {
	doc := markdownAt(docs, i)
	switch item.Kind {
	case KindAssistant:
		return renderAssistant(doc, item, colors, width, 0, false)
	case KindReasoning:
		return renderReasoning(doc, item, colors, width, 0, false, showReasoning)
	case KindTool:
		return renderTool(item, colors, expanded)
	case KindUser:
		return renderUser(doc, item, colors, width)
	default:
		return nil
	}
}

func renderDeltaRow(docs *[]*components.Markdown, i int, item Item, colors *uikit.Colors, width int, sinceMs int64, streaming bool, expanded, showReasoning bool) ranch.Element {
	doc := markdownAt(docs, i)
	switch item.Kind {
	case KindAssistant:
		return renderAssistant(doc, item, colors, width, sinceMs, streaming)
	case KindReasoning:
		return renderReasoning(doc, item, colors, width, sinceMs, streaming, showReasoning)
	case KindTool:
		return renderTool(item, colors, expanded)
	case KindUser:
		return renderUser(doc, item, colors, width)
	default:
		return nil
	}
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
