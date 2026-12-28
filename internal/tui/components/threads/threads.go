// Package threads renders the conversation transcript.
package threads

import (
	"slices"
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

type state struct {
	Items []Item
}

// Threads is the transcript pane. It renders through a ListView builder, so
// only rows in the viewport are built and painted. docs holds one markdown
// renderer per row, owned by the render goroutine, so a row's document and its
// prefix cache survive across frames.
type Threads struct {
	store  *ranch.Store[state]
	docs   []*components.Markdown
	offset *ranch.Store[int]
	follow *components.Follower
	clip   atomic.Int64
	extent atomic.Int64
	// clock ticks while a markdown row settles so the frame redraws the fade.
	clock *ranch.Store[int64]
	live  *ranch.Store[liveState]
	// reasoningStart is the unix millisecond the trailing reasoning row began
	// streaming, or zero when no reasoning row is open.
	reasoningStart atomic.Int64
	// docsLen is the transcript length docs was last trimmed for.
	docsLen int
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
		store:  ranch.NewStore(state{Items: append([]Item(nil), items...)}),
		offset: offset,
		follow: components.NewFollower(offset),
		clock:  ranch.NewStore(int64(0)),
		live:   ranch.NewStore(liveState{Times: make(map[int]int64)}),
	}
	offset.Subscribe(func() {
		threads.follow.Follow(int(threads.extent.Load()), int(threads.clip.Load()))
	})
	return threads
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

// SetItems replaces the transcript rows.
func (t *Threads) SetItems(items []Item) {
	t.resetLive()
	t.reasoningStart.Store(0)
	t.store.Update(func(s *state) { s.Items = append([]Item(nil), items...) })
}

// Append adds one row to the transcript.
func (t *Threads) Append(item Item) {
	t.store.Update(func(s *state) { s.Items = append(s.Items, item) })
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
		items := cloneItems(s.Items)
		if n := len(items); n > 0 && items[n-1].Kind == KindAssistant {
			items[n-1].Text += delta
			touched = n - 1
			s.Items = items
			return
		}
		items = append(items, Item{Kind: KindAssistant, Text: delta})
		touched = len(items) - 1
		s.Items = items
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
		items := cloneItems(s.Items)
		if n := len(items); n > 0 && items[n-1].Kind == KindReasoning {
			items[n-1].Text += delta
			touched = n - 1
			s.Items = items
			return
		}
		items = append(items, Item{Kind: KindReasoning, Text: delta})
		touched = len(items) - 1
		started = true
		s.Items = items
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
		items := cloneItems(s.Items)
		for i := len(items) - 1; i >= 0; i-- {
			if items[i].Kind == KindReasoning {
				items[i].DurationMs = elapsed
				s.Items = items
				return
			}
		}
	})
}

// StartTool appends a tool row for a call that just started.
func (t *Threads) StartTool(name, args string) {
	t.FinishReasoning()
	t.store.Update(func(s *state) {
		s.Items = append(s.Items, Item{Kind: KindTool, Name: name, Args: args, Running: true})
	})
}

// FinishTool updates the latest matching tool row with its result or error.
func (t *Threads) FinishTool(name, result, errText string) {
	text := result
	if errText != "" {
		text = errText
	}
	t.store.Update(func(s *state) {
		items := cloneItems(s.Items)
		for i := len(items) - 1; i >= 0; i-- {
			if items[i].Kind != KindTool || items[i].Name != name {
				continue
			}
			items[i].Text = text
			items[i].Running = false
			items[i].Failed = errText != ""
			s.Items = items
			return
		}
		items = append(items, Item{Kind: KindTool, Name: name, Text: text, Failed: errText != ""})
		s.Items = items
	})
}

// AppendError appends an assistant error notice.
func (t *Threads) AppendError(text string) {
	if text == "" {
		return
	}
	t.store.Update(func(s *state) {
		s.Items = append(s.Items, Item{Kind: KindAssistant, Text: "error: " + text})
	})
}

// Snapshot returns a copy of the transcript rows.
func (t *Threads) Snapshot() []Item {
	return cloneItems(t.store.Get().Items)
}

func cloneItems(items []Item) []Item {
	return append([]Item(nil), items...)
}

// Render implements ranch.Component. ListView builds rows on demand from the
// snapshot the scope read, so a delta selects the row near the viewport and
// leaves the rest unbuilt.
func (t *Threads) Render() ranch.Element {
	items := ranch.UseEqual(t.store, func(s *state) []Item {
		return slices.Clone(s.Items)
	}, slices.Equal)
	expanded := ranch.Use(tuistate.View, func(s *tuistate.ViewState) bool { return s.ToolsExpanded })
	showReasoning := ranch.Use(tuistate.View, func(s *tuistate.ViewState) bool { return s.ShowReasoning })
	colors := uikit.UseColors()
	width := max(ranch.TerminalSize().Width, 1)
	// The clock tick keeps the opacity fade redrawing while a row settles.
	_ = ranch.Use(t.clock, func(v *int64) int64 { return *v })
	now := time.Now().UnixMilli()
	live := t.liveTimes()
	if len(t.docs) != t.docsLen {
		t.docsLen = len(items)
		if len(t.docs) > len(items) {
			clear(t.docs[len(items):])
			t.docs = t.docs[:len(items)]
		}
		if base := max(len(items)-docRetain, 0); len(t.docs) > base {
			clear(t.docs[:base])
		}
	}
	clip := int(t.clip.Load())
	list := ranch.ListView{
		Style:  ranch.ScrollStyle{Height: max(clip, 0)},
		Offset: t.offset,
		Count:  len(items),
		Order:  ranch.OrderDesc,
		Row: func(i int) ranch.Element {
			if i < 0 || i >= len(items) {
				return nil
			}
			row := t.row(i, items[i], &colors, width, now, live, expanded, showReasoning)
			if row == nil {
				return nil
			}
			return ranch.Box{
				Style:    ranch.BoxStyle{Padding: ranch.Padding{Bottom: 1}},
				Children: []ranch.Element{row},
			}
		},
	}
	if clip <= 0 {
		t.extent.Store(0)
		t.follow.Pin()
		if t.offset.Get() != 0 {
			t.offset.Set(0)
		}
	} else {
		extent, viewport := list.ScrollExtent(ranch.Size{Width: width, Height: clip}, ranch.Env{})
		t.extent.Store(int64(extent))
		t.follow.Follow(extent, viewport)
	}
	return ranch.Box{
		Style:    ranch.BoxStyle{Flex: ranch.StyleFlexCol, Grow: 1, Shrink: 1},
		Children: []ranch.Element{list},
	}
}

func (t *Threads) row(i int, item Item, colors *uikit.Colors, width int, now int64, live map[int]int64, expanded, showReasoning bool) ranch.Element {
	sinceMs, streaming := int64(0), false
	if at, ok := live[i]; ok {
		sinceMs, streaming = now-at, true
	}
	switch item.Kind {
	case KindAssistant:
		return t.renderAssistant(i, item, colors, width, sinceMs, streaming)
	case KindReasoning:
		return t.renderReasoning(i, item, colors, width, sinceMs, streaming, showReasoning)
	case KindTool:
		return renderTool(item, colors, expanded)
	case KindUser:
		return t.renderUser(i, item, colors, width)
	default:
		return nil
	}
}

// markdown returns the row's markdown renderer, creating it on first paint.
func (t *Threads) markdown(i int) *components.Markdown {
	for len(t.docs) <= i {
		t.docs = append(t.docs, nil)
	}
	if t.docs[i] == nil {
		t.docs[i] = &components.Markdown{}
	}
	return t.docs[i]
}
