// Package state holds the TUI global store. Features read it inside Render
// through ranch.Use and change it through the action functions in this
// package.
package state

import (
	"encoding/json"
	"sync"

	"github.com/bluespada/ranch"

	"github.com/bluespada/ox/internal/schema/events"
	"github.com/bluespada/ox/internal/schema/events/payload"
)

// Role marks who produced a transcript entry.
type Role uint8

const (
	RoleUser Role = iota
	RoleAssistant
	RoleTool
	RoleSystem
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
}

// Status is the state of the footer and loading indicator: the model, effort,
// whether a turn is running, and the tool the loading indicator names while
// one runs.
type Status struct {
	Model    string
	Effort   string
	Busy     bool
	Activity string
}

// Queued is one message waiting in the steering or follow-up queue. Mode is
// "steer" or "followup".
type Queued struct {
	Text string
	Mode string
}

// MenuKind says what the completion menu is completing: /command, @file, or
// $skill.
type MenuKind uint8

const (
	KindCommand MenuKind = iota
	KindFile
	KindSkill
)

// Completion is one suggestion in the menu below the composer.
type Completion struct {
	Value       string
	Label       string
	Description string
}

// Menu is the completion list drawn under the composer. Start and End are
// rune offsets of the token it completes in Draft; an empty Items hides it.
type Menu struct {
	Kind     MenuKind
	Start    int
	End      int
	Items    []Completion
	Selected int
}

// State is the whole screen state. Inline is true when the shell draws inline
// instead of on the alternate screen: the transcript then keeps its natural
// height instead of filling the viewport.
type State struct {
	Entries []Entry
	Queue   []Queued
	Draft   string
	Menu    Menu
	Cursor  ranch.InputCursor
	Status  Status
	Inline  bool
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
	st.Entries = append(st.Entries,
		Entry{Role: RoleUser, Text: prompt},
		Entry{Role: RoleAssistant, Pending: true},
	)
	st.Status.Busy = true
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
// the runtime delivers it.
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
	s.Update(func(st *State) { st.Entries = nil })
}

// Note appends a system entry, used for queue rejections and drop reasons.
func Note(s *Store, text string) {
	s.Update(func(st *State) {
		st.Entries = append(st.Entries, Entry{Role: RoleSystem, Text: text})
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
	s.Update(func(st *State) {
		if n := len(st.Entries); n > 0 {
			last := &st.Entries[n-1]
			if last.Role == RoleAssistant && last.Pending && last.Error == "" {
				last.Text += delta
				return
			}
		}
		st.Entries = append(st.Entries, Entry{Role: RoleAssistant, Text: delta, Pending: true})
	})
}

// StartTool settles the trailing assistant entry, drops an empty pending
// placeholder, and appends a pending tool entry. It returns the tool entry's
// index.
func StartTool(s *Store, name, args string) int {
	index := 0
	s.Update(func(st *State) {
		if n := len(st.Entries); n > 0 {
			last := &st.Entries[n-1]
			if last.Role == RoleAssistant && last.Pending {
				if last.Text == "" && last.Error == "" {
					st.Entries = st.Entries[:n-1]
				} else {
					last.Pending = false
				}
			}
		}
		index = len(st.Entries)
		entry := Entry{Role: RoleTool, Name: name, Args: args, Pending: true}
		st.Entries = append(st.Entries, entry)
		st.Status.Activity = toolActivity(entry)
	})
	return index
}

// EndTool marks the tool entry at index settled with its result or error.
func EndTool(s *Store, index int, result, errText string) {
	s.Update(func(st *State) {
		if index < 0 || index >= len(st.Entries) {
			return
		}
		entry := &st.Entries[index]
		entry.Pending = false
		entry.Result = result
		entry.Error = errText
		// Activity stays until the next tool starts or the turn ends, so the
		// loading indicator keeps naming the work instead of falling back to
		// Working... between tools.
	})
}

// CancelTool marks the tool entry at index stopped before it finished.
func CancelTool(s *Store, index int) {
	s.Update(func(st *State) {
		if index < 0 || index >= len(st.Entries) {
			return
		}
		entry := &st.Entries[index]
		entry.Pending = false
		entry.Cancelled = true
	})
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
	s.Update(func(st *State) {
		settled := false
		for i := len(st.Entries) - 1; i >= 0; i-- {
			entry := &st.Entries[i]
			if entry.Role == RoleTool && entry.Pending {
				entry.Pending = false
			}
			if entry.Role == RoleAssistant && entry.Pending {
				entry.Pending = false
				if errText != "" {
					entry.Error = errText
				}
				settled = true
				break
			}
		}
		if errText != "" && !settled {
			st.Entries = append(st.Entries, Entry{Role: RoleAssistant, Error: errText})
		}
		st.Status.Busy = false
		st.Status.Activity = ""
	})
}

// AddEntry appends an entry and returns its index.
func AddEntry(s *Store, entry Entry) int {
	index := 0
	s.Update(func(st *State) {
		index = len(st.Entries)
		st.Entries = append(st.Entries, entry)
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

// SetMenu replaces the completion menu.
func SetMenu(s *Store, menu Menu) {
	s.Update(func(st *State) {
		if menu.Selected < 0 || menu.Selected >= len(menu.Items) {
			menu.Selected = 0
		}
		st.Menu = menu
	})
}

// MoveMenu moves the selection by delta, wrapping around the items.
func MoveMenu(s *Store, delta int) {
	s.Update(func(st *State) {
		if len(st.Menu.Items) == 0 {
			return
		}
		n := len(st.Menu.Items)
		st.Menu.Selected = ((st.Menu.Selected+delta)%n + n) % n
	})
}

// CloseMenu hides the completion menu.
func CloseMenu(s *Store) {
	s.Update(func(st *State) { st.Menu = Menu{} })
}

// SetStatus replaces the status bar state.
func SetStatus(s *Store, status Status) {
	s.Update(func(st *State) { st.Status = status })
}

// Reducer folds a turn's events into the store. The bus runs a separate
// handler goroutine per event name, so events that share a turn can arrive out
// of order; the reducer buffers by Seq and applies only up to the next
// expected sequence number.
type Reducer struct {
	store *Store

	mu    sync.Mutex
	tools []int
	next  uint64
	held  map[uint64]payload.TurnEvent
}

// NewReducer returns a reducer writing to s.
func NewReducer(s *Store) *Reducer {
	return &Reducer{store: s, next: 1, held: map[uint64]payload.TurnEvent{}}
}

// Apply buffers ev until every earlier sequence number has been applied, then
// folds the ready run into the store.
func (r *Reducer) Apply(ev payload.TurnEvent) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if ev.Seq == 0 {
		r.fold(ev)
		return
	}
	if ev.Seq < r.next {
		return
	}
	r.held[ev.Seq] = ev
	for {
		next, ok := r.held[r.next]
		if !ok {
			return
		}
		delete(r.held, r.next)
		r.next++
		r.fold(next)
	}
}

// fold applies one event in sequence order.
func (r *Reducer) fold(ev payload.TurnEvent) {
	switch ev.Type {
	case events.EventTextDelta:
		AssistantDelta(r.store, ev.Text)
	case events.EventToolCallStart:
		r.tools = append(r.tools, StartTool(r.store, ev.Name, string(ev.Arguments)))
	case events.EventToolCallEnd:
		EndTool(r.store, r.pop(), ev.Result, ev.Error)
	case events.EventToolCallCanceled:
		CancelTool(r.store, r.pop())
	case events.EventTurnEnd, events.EventTurnCanceled:
		r.tools = r.tools[:0]
		FinishTurn(r.store, ev.Error)
	case events.EventDone, events.EventError:
		// Numbered so the sequence stays contiguous; the turn end settles
		// the screen.
	}
}

func (r *Reducer) pop() int {
	n := len(r.tools)
	if n == 0 {
		return -1
	}
	index := r.tools[n-1]
	r.tools = r.tools[:n-1]
	return index
}
