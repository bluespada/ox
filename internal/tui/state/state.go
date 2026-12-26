// Package state holds the TUI global store. Features read it inside Render
// through ranch.Use and change it through the action functions in this
// package.
package state

import (
	"encoding/json"
	"strings"
	"sync/atomic"
	"time"

	"github.com/bluespada/ox/internal/schema/events"
	"github.com/bluespada/ox/internal/schema/events/payload"
	"github.com/bluespada/ox/internal/schema/transport"
	"github.com/bluespada/ox/internal/tui/complete"
	"github.com/bluespada/ranch"
)

// Role marks who produced a transcript entry.
type Role uint8

const (
	RoleUser Role = iota
	RoleAssistant
	RoleTool
	RoleSystem
	RoleCompact
	RoleCompactNotice
)

// Entry is one transcript row. Pending marks an assistant or tool entry that
// is still running. Text is the user prompt, the assistant markdown, or a
// system note. Tool entries use Name, Args, and Result, with Error set when the
// call failed and Cancelled when it was stopped.
type Entry struct {
	Role      Role
	Name      string
	Args      string
	Result    string
	Text      string
	Pending   bool
	Error     string
	Cancelled bool

	// TokensBefore and TokensAfter are a compaction row's context sizes.
	TokensBefore int
	TokensAfter  int

	// ID identifies the entry for its whole life, so a view can keep per-row
	// state (a markdown document, its stream clock) across revision changes.
	// It is assigned on first bump and never changes.
	ID uint64

	// Rev changes whenever the entry changes, so a view can cache the measured
	// height of a row and reuse it while the revision holds. It is exported so
	// ranch can snapshot an Entry in a frame dependency; an unexported field
	// makes the whole selection volatile and draws a frame on every change.
	Rev uint64

	// StartedAtMs is when a tool call started in Unix milliseconds; DurationMs
	// is its measured wall time once it settled.
	StartedAtMs int64
	DurationMs  int64
}

// Version reports the entry's version, which changes whenever the entry does.
// A view uses it to cache work per row state.
func (e Entry) Version() uint64 { return e.Rev }

// bumpEntry gives an entry a fresh version, so a changed row never matches a
// height cached for an earlier state. Unchanged rows keep their version and
// their cached height. It also assigns the entry's ID once, so per-row state
// keyed by ID survives the revision change.
func bumpEntry(entry *Entry) {
	if entry.ID == 0 {
		entry.ID = entryVersion.Add(1)
	}
	entry.Rev = entryVersion.Add(1)
}

// bump records a structural entry change: the entry's shape or position
// changed, so both the committed list and the streaming tail get a new
// version.
func (st *State) bump(entry *Entry) {
	bumpEntry(entry)
	st.CommitRev++
	st.StreamRev++
}

// streamBump records a pending entry's content change. Only the streaming tail
// gets a new version, so the committed transcript stays cached while text
// streams in.
func (st *State) streamBump(entry *Entry) {
	bumpEntry(entry)
	st.StreamRev++
}

// entryVersion numbers entry identities and versions across the process.
var entryVersion atomic.Uint64

// Status is the state of the status line and loading indicator: the model,
// effort, whether a turn is running, the tool the loading indicator names
// while one runs, and the context window and spend figures the status line
// shows.
type Status struct {
	Model      string
	Effort     string
	Busy       bool
	Compacting bool
	Activity   string
	// TurnStart is when the running turn began; TurnInput and TurnOutput
	// hold the newest response's tokens for the loading indicator, replaced
	// on each request rather than summed across the session. Reasoning is
	// true while the model streams reasoning, which the transcript hides.
	TurnStart  time.Time
	TurnInput  int
	TurnOutput int
	Reasoning  bool
	// ContextUsed and ContextWindow bound the context figure; a zero window
	// hides it.
	ContextUsed   int
	ContextWindow int
	// Usage sums the conversation's responses; LastUsage is the newest one
	// that reported a prompt, so the cache hit share matches the last request.
	Usage     *transport.Usage
	LastUsage *transport.Usage
}

// Queued is one message waiting in the steering or follow-up queue. Mode is
// "steer" or "followup".
type Queued struct {
	Text string
	Mode string
}

// MenuKind and Completion are the completion vocabulary owned by the complete
// package; state re-exports them so callers keep one import.
type MenuKind = complete.Kind

// Completion is one suggestion in the menu below the composer.
type Completion = complete.Completion

// Menu is the completion list drawn under the composer. Start and End are
// rune offsets of the token it completes in Draft; an empty Items hides it.
type Menu struct {
	Kind     MenuKind
	Start    int
	End      int
	Items    []Completion
	Selected int
}

// SessionItem is one row in the resume picker.
type SessionItem struct {
	ID        string
	CWD       string
	Preview   string
	UpdatedAt string
	Age       string
	Entries   int
	Turns     int
	// Model and Effort are the session's saved choices, empty when it
	// followed the configured defaults.
	Model  string
	Effort string
}

// SessionPicker is the /resume list drawn over the transcript. Items holds
// the rows for the active tab and the composer draft; Selected is the
// highlighted row.
type SessionPicker struct {
	Open     bool
	Tab      int
	Items    []SessionItem
	Selected int
}

// State is the whole screen state. Inline is true when the shell draws inline
// instead of on the alternate screen: the transcript then keeps its natural
// height instead of filling the viewport.
type State struct {
	Entries []Entry
	// CommitRev bumps when a settled entry or the entry list changes.
	// StreamRev bumps when the pending tail changes on its own, such as a
	// streamed text delta. A reader of one is not invalidated by the other.
	CommitRev uint64
	StreamRev uint64
	Queue    []Queued
	Draft    string
	Menu     Menu
	Cursor   ranch.InputCursor
	Status   Status
	Inline   bool
	Sessions SessionPicker
	// Shortcuts is true while the ? help panel lists the key bindings.
	Shortcuts bool

	// savedDraft is the composer draft set aside while a query menu owns the
	// input, given back when the picker closes.
	savedDraft string

	// turnTracker is the reducer's turn-event sequencing state. It lives in
	// the store so the store lock covers it.
	turnTracker turnTracker

	// compactTracker is the reducer's compaction-event sequencing state.
	compactTracker compactTracker
}

type turnTracker struct {
	tools []int
	next  uint64
	held  map[uint64]payload.TurnEvent
	ready []payload.TurnEvent
}

type compactTracker struct {
	seen  bool
	cycle uint64
	next  uint64
	held  map[uint64]payload.CompactionPayload
	ready []payload.CompactionPayload
}

// Streaming reports whether the transcript has a pending tail, which the
// StreamingTranscript half draws while a turn runs.
func (s State) Streaming() bool {
	return pendingCut(s.Entries) < len(s.Entries)
}

// pendingCut is the index where the trailing pending entries start.
func pendingCut(list []Entry) int {
	cut := len(list)
	for cut > 0 && list[cut-1].Pending {
		cut--
	}
	return cut
}

// Store is the shared global store. It is a ranch.Store, so every method is
// safe from any goroutine and wakes the frame loop.
type Store = ranch.Store[State]

// New returns an empty store seeded with initial.
func New(initial State) *Store { return ranch.NewStore(initial) }

// Submit records prompt as a user entry, appends a pending assistant
// placeholder, clears the draft, and marks the turn busy. It is called when
// a turn starts, not when a message is queued.
func Submit(s *Store, prompt string) {
	s.Update(func(st *State) {
		recordUser(st, prompt)
		st.Draft = ""
		st.Cursor = ranch.InputCursor{}
	})
}

func recordUser(st *State, prompt string) {
	st.Entries = append(st.Entries, Entry{Role: RoleUser, Text: prompt}, Entry{Role: RoleAssistant, Pending: true})
	n := len(st.Entries)
	st.bump(&st.Entries[n-2])
	st.bump(&st.Entries[n-1])
	st.Status.Busy = true
	st.Status.TurnStart = time.Now()
	st.Status.TurnInput = 0
	st.Status.TurnOutput = 0
	st.Status.Reasoning = false
}

// Enqueue appends a message to the visible queue and clears the draft. It
// writes a fresh slice so a reader holding the previous one keeps it intact.
func Enqueue(s *Store, text, mode string) {
	s.Update(func(st *State) {
		next := make([]Queued, len(st.Queue), len(st.Queue)+1)
		copy(next, st.Queue)
		st.Queue = append(next, Queued{Text: text, Mode: mode})
		st.Draft = ""
		st.Cursor = ranch.InputCursor{}
	})
}

// DeliverQueued removes the oldest queued message matching text and records
// it as a user entry, so a queued message enters the transcript only when
// the runtime delivers it. The entry is recorded whether or not the message
// was still queued; the return reports whether one was removed.
func DeliverQueued(s *Store, text string) bool {
	found := false
	s.Update(func(st *State) {
		for i, item := range st.Queue {
			if item.Text != text {
				continue
			}
			next := make([]Queued, 0, len(st.Queue)-1)
			next = append(next, st.Queue[:i]...)
			next = append(next, st.Queue[i+1:]...)
			st.Queue = next
			found = true
			break
		}
		recordUser(st, text)
	})
	return found
}

// ClearTranscript removes every transcript entry.
func ClearTranscript(s *Store) {
	s.Update(func(st *State) {
		st.Entries = nil
		st.CommitRev++
		st.StreamRev++
	})
}

// LoadTranscript replaces every transcript entry in one Update, used when a
// resumed session is replayed into the screen.
func LoadTranscript(s *Store, entries []Entry) {
	s.Update(func(st *State) {
		st.Entries = entries
		for i := range st.Entries {
			st.bump(&st.Entries[i])
		}
	})
}

// Note appends a system entry, used for queue rejections and drop reasons.
func Note(s *Store, text string) {
	s.Update(func(st *State) {
		st.Entries = append(st.Entries, Entry{Role: RoleSystem, Text: text})
		st.bump(&st.Entries[len(st.Entries)-1])
	})
}

// ClearQueue empties the visible queue.
func ClearQueue(s *Store) {
	s.Update(func(st *State) { st.Queue = nil })
}

// AssistantDelta appends streamed assistant text. The text goes to the
// trailing pending assistant entry; when the last entry is not one, such as
// after a tool row, a new assistant entry is appended. That keeps every text
// segment in the order it streamed, between the tool calls.
func AssistantDelta(s *Store, delta string) {
	if delta == "" {
		return
	}
	s.Update(func(st *State) { assistantDelta(st, delta) })
}

// assistantDelta appends delta to the trailing pending assistant entry, or
// starts one. The reducer calls it inside its own Update.
func assistantDelta(st *State, delta string) {
	if delta == "" {
		return
	}
	if n := len(st.Entries); n > 0 {
		last := &st.Entries[n-1]
		if last.Role == RoleAssistant && last.Pending && last.Error == "" {
			last.Text += delta
			st.streamBump(last)
			return
		}
	}
	st.Entries = append(st.Entries, Entry{Role: RoleAssistant, Text: delta, Pending: true})
	st.streamBump(&st.Entries[len(st.Entries)-1])
}

// StartTool settles the trailing assistant entry, drops an empty pending
// placeholder, and appends a pending tool entry. It returns the tool entry's
// index.
func StartTool(s *Store, name, args string) int {
	index := 0
	s.Update(func(st *State) { index = startTool(st, name, args) })
	return index
}

// startTool settles the trailing assistant entry, drops an empty pending
// placeholder, appends a pending tool entry, and returns its index.
func startTool(st *State, name, args string) int {
	if n := len(st.Entries); n > 0 {
		last := &st.Entries[n-1]
		if last.Role == RoleAssistant && last.Pending {
			if last.Text == "" && last.Error == "" {
				st.Entries = st.Entries[:n-1]
			} else {
				last.Pending = false
				st.bump(last)
			}
		}
	}
	index := len(st.Entries)
	entry := Entry{Role: RoleTool, Name: name, Args: args, Pending: true, StartedAtMs: time.Now().UnixMilli()}
	st.Entries = append(st.Entries, entry)
	st.bump(&st.Entries[index])
	st.Status.Activity = toolActivity(entry)
	st.Status.Reasoning = false
	return index
}

// EndTool marks the tool entry at index settled with its result or error.
func EndTool(s *Store, index int, result, errText string) {
	s.Update(func(st *State) { endTool(st, index, result, errText, 0) })
}

// endTool marks the tool entry at index settled. Activity stays until the next
// tool starts or the turn ends, so the loading indicator keeps naming the work
// instead of falling back to Working... between tools.
func endTool(st *State, index int, result, errText string, durationMs int64) {
	if index < 0 || index >= len(st.Entries) {
		return
	}
	entry := &st.Entries[index]
	entry.Pending = false
	entry.Result = resultSummary(result)
	entry.Error = errText
	entry.DurationMs = measuredDuration(entry, durationMs)
	st.bump(entry)
}

// measuredDuration takes the caller's measured time when present and otherwise
// falls back to the wall time since the tool entry started.
func measuredDuration(entry *Entry, durationMs int64) int64 {
	if durationMs > 0 {
		return durationMs
	}
	if entry.StartedAtMs == 0 {
		return 0
	}
	return max(time.Now().UnixMilli()-entry.StartedAtMs, 0)
}

// resultSummary bounds a stored tool result to what the transcript row can
// show, so a large result never bloats the store or the copy each frame reads.
func resultSummary(result string) string {
	const maxLines, maxRunes = 6, 200
	lines := strings.Split(result, "\n")
	kept := lines[:min(len(lines), maxLines)]
	runes := []rune(strings.Join(kept, "\n"))
	if len(runes) > maxRunes {
		runes = runes[:maxRunes]
	}
	return string(runes)
}

// CancelTool marks the tool entry at index stopped before it finished.
func CancelTool(s *Store, index int) {
	s.Update(func(st *State) { cancelTool(st, index, 0) })
}

// cancelTool marks the tool entry at index stopped before it finished.
func cancelTool(st *State, index int, durationMs int64) {
	if index < 0 || index >= len(st.Entries) {
		return
	}
	entry := &st.Entries[index]
	entry.Pending = false
	entry.Cancelled = true
	entry.DurationMs = measuredDuration(entry, durationMs)
	st.bump(entry)
}

// toolActivity names a running tool for the loading indicator: the status
// field of its JSON arguments when set, otherwise the tool name.
func toolActivity(entry Entry) string {
	var args struct {
		Status string `json:"status"`
	}
	if json.Unmarshal([]byte(entry.Args), &args) == nil && args.Status != "" {
		return args.Status
	}
	return entry.Name
}

// FinishTurn settles every pending entry and clears Busy. errText becomes the
// error of the trailing assistant entry, or a new assistant entry when the
// turn ended between segments.
func FinishTurn(s *Store, errText string) {
	s.Update(func(st *State) { finishTurn(st, errText) })
}

// finishTurn settles every pending entry and clears Busy. errText belongs to
// the newest pending assistant entry; earlier pending assistant entries settle
// without an error, because a queued message delivered mid-turn appends a
// fresh placeholder and the turn can end with more than one left pending.
func finishTurn(st *State, errText string) {
	settled := false
	for i := len(st.Entries) - 1; i >= 0; i-- {
		entry := &st.Entries[i]
		if entry.Role == RoleTool && entry.Pending {
			entry.Pending = false
			st.bump(entry)
		}
		if entry.Role == RoleAssistant && entry.Pending {
			entry.Pending = false
			if errText != "" && !settled {
				entry.Error = errText
				settled = true
			}
			st.bump(entry)
			continue
		}
	}
	if errText != "" && !settled {
		st.Entries = append(st.Entries, Entry{Role: RoleAssistant, Error: errText})
		st.bump(&st.Entries[len(st.Entries)-1])
	}
	st.Status.Busy = false
	st.Status.Activity = ""
	st.Status.TurnStart = time.Time{}
	st.Status.Reasoning = false
}

// AddEntry appends an entry and returns its index.
func AddEntry(s *Store, entry Entry) int {
	index := 0
	s.Update(func(st *State) {
		index = len(st.Entries)
		st.Entries = append(st.Entries, entry)
		st.bump(&st.Entries[index])
	})
	return index
}

// SetDraft replaces the composer draft.
func SetDraft(s *Store, text string) {
	s.Update(func(st *State) { st.Draft = text })
}

// SetCursor replaces the composer caret.
func SetCursor(s *Store, cursor ranch.InputCursor) {
	s.Update(func(st *State) { st.Cursor = cursor })
}

// Composer is one composer transition: the store value plus the menu helpers
// it needs. Each method is a single Update, so an action that edits the draft
// and the menu together applies as one change.
type Composer struct{ Store *Store }

// Edit records a draft edit and the menu recomputed from it in one Update.
func (c Composer) Edit(draft string, cursor ranch.InputCursor, menu Menu) {
	c.Store.Update(func(st *State) {
		st.Draft = draft
		st.Cursor = cursor
		st.Menu = menu
	})
}

// Close hides the completion menu when one is open and reports whether it did.
func (c Composer) Close() bool {
	closed := false
	c.Store.Update(func(st *State) {
		if len(st.Menu.Items) == 0 {
			return
		}
		st.Menu = Menu{}
		closed = true
	})
	return closed
}

// Move moves the menu selection by delta, wrapping around the items, and
// reports whether a menu was open.
func (c Composer) Move(delta int) bool {
	moved := false
	c.Store.Update(func(st *State) {
		if len(st.Menu.Items) == 0 {
			return
		}
		n := len(st.Menu.Items)
		st.Menu.Selected = ((st.Menu.Selected+delta)%n + n) % n
		moved = true
	})
	return moved
}

// Accept applies the selected completion into the draft, closes the menu, and
// moves the caret after the inserted value. It reports whether a menu was open.
func (c Composer) Accept() bool {
	accepted := false
	c.Store.Update(func(st *State) {
		menu := st.Menu
		if len(menu.Items) == 0 {
			return
		}
		index := min(max(menu.Selected, 0), len(menu.Items)-1)
		draft, caret := complete.Apply(st.Draft, menu.Start, menu.End, menu.Kind, menu.Items[index].Value)
		st.Draft = draft
		st.Cursor = caret
		st.Menu = Menu{}
		accepted = true
	})
	return accepted
}

// ReplaceDraft replaces the draft, clears the caret, and closes the menu in
// one Update.
func (c Composer) ReplaceDraft(text string) {
	c.Store.Update(func(st *State) {
		st.Draft = text
		st.Cursor = ranch.InputCursor{}
		st.Menu = Menu{}
	})
}

// ClearDraft empties the draft and caret when the draft is not empty and
// reports whether it did.
func (c Composer) ClearDraft() bool {
	cleared := false
	c.Store.Update(func(st *State) {
		if st.Draft == "" {
			return
		}
		st.Draft = ""
		st.Cursor = ranch.InputCursor{}
		cleared = true
	})
	return cleared
}

// OpenSessions shows the resume picker, seeding it with items. Like fx's
// query menus, it clears the composer first and sets the draft aside, so the
// input starts empty as the filter and comes back when the picker closes.
func OpenSessions(s *Store, items []SessionItem) {
	s.Update(func(st *State) {
		st.savedDraft = st.Draft
		st.Draft = ""
		st.Cursor = ranch.InputCursor{}
		st.Menu = Menu{}
		st.Sessions = SessionPicker{Open: true, Items: items}
	})
}

// SetSessions replaces the picker's tab and rows and resets the selection to
// the top. Switching back to the same tab and rows only reloads them in
// place, keeping the highlight.
func SetSessions(s *Store, tab int, items []SessionItem) {
	s.Update(func(st *State) {
		if !st.Sessions.Open {
			return
		}
		if st.Sessions.Tab != tab {
			st.Sessions.Selected = 0
		}
		st.Sessions.Tab = tab
		st.Sessions.Items = items
	})
}

// SessionQuery reloads the picker's rows for the active tab and query without
// touching the highlight, which the caller clamps once the rows land.
func SessionQuery(s *Store, items []SessionItem) {
	s.Update(func(st *State) {
		if !st.Sessions.Open {
			return
		}
		st.Sessions.Items = items
		if n := len(items); st.Sessions.Selected >= n {
			st.Sessions.Selected = max(n-1, 0)
		}
	})
}

// CloseSessions hides the resume picker and gives back the draft it set
// aside.
func CloseSessions(s *Store) {
	s.Update(func(st *State) {
		st.Sessions = SessionPicker{}
		st.Draft = st.savedDraft
		st.savedDraft = ""
		st.Cursor = ranch.InputCursor{}
		st.Menu = Menu{}
	})
}

// MoveSession moves the highlight by delta, clamped at both ends like fx's
// picker, and reports whether the picker was open.
func MoveSession(s *Store, delta int) bool {
	moved := false
	s.Update(func(st *State) {
		if !st.Sessions.Open || len(st.Sessions.Items) == 0 {
			return
		}
		n := len(st.Sessions.Items)
		st.Sessions.Selected = min(max(st.Sessions.Selected+delta, 0), n-1)
		moved = true
	})
	return moved
}

// SetStatus replaces the status bar state.
func SetStatus(s *Store, status Status) {
	s.Update(func(st *State) { st.Status = status })
}

// Reducer folds a turn's events into the store. The bus runs a separate
// handler goroutine per event name, so events that share a turn can arrive out
// of order; the reducer buffers by Seq and applies only up to the next
// expected sequence number. The sequencing state lives in State, so the
// store's own lock covers it.
type Reducer struct {
	store *Store
}

// NewReducer returns a reducer writing to s.
func NewReducer(s *Store) *Reducer {
	return &Reducer{store: s}
}

// Apply buffers ev until every earlier sequence number is applied.
func (r *Reducer) Apply(ev payload.TurnEvent) {
	r.store.Update(func(st *State) {
		t := &st.turnTracker
		if t.next == 0 {
			t.next = 1
		}
		if ev.Seq == 0 {
			t.ready = append(t.ready, ev)
		} else if ev.Seq >= t.next {
			if t.held == nil {
				t.held = map[uint64]payload.TurnEvent{}
			}
			t.held[ev.Seq] = ev
			for {
				next, ok := t.held[t.next]
				if !ok {
					break
				}
				delete(t.held, t.next)
				t.next++
				t.ready = append(t.ready, next)
			}
		}
		for _, ready := range t.ready {
			r.fold(st, ready)
		}
		t.ready = nil
	})
}

// fold applies one event to st in sequence order. It runs inside the store
// Update closure, so it reads and writes st directly and never calls the store.
func (r *Reducer) fold(st *State, ev payload.TurnEvent) {
	t := &st.turnTracker
	switch ev.Type {
	case events.EventReasoningDelta:
		st.Status.Reasoning = true
	case events.EventTextDelta:
		st.Status.Reasoning = false
		assistantDelta(st, ev.Text)
	case events.EventToolCallStart:
		t.tools = append(t.tools, startTool(st, ev.Name, string(ev.Arguments)))
	case events.EventToolCallEnd:
		endTool(st, t.pop(), ev.Result, ev.Error, ev.DurationMs)
	case events.EventToolCallCanceled:
		cancelTool(st, t.pop(), ev.DurationMs)
	case events.EventTurnEnd, events.EventTurnCanceled:
		t.tools = t.tools[:0]
		finishTurn(st, ev.Error)
	case events.EventDone, events.EventError:
		// Numbered so the sequence stays contiguous; the turn end settles
		// the screen.
	}
}

func (t *turnTracker) pop() int {
	n := len(t.tools)
	if n == 0 {
		return -1
	}
	index := t.tools[n-1]
	t.tools = t.tools[:n-1]
	return index
}
