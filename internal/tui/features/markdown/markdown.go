// Package markdown wraps the ranch-ui-kit Markdown component for one transcript
// row. The kit owns parsing, syntax highlighting, and the stream effect; this
// package holds the row's source, buffers the arriving delta in a FIFO, and
// releases it at Speed runes per second into the kit's Live call.
package markdown

import (
	"time"

	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"
	"github.com/bluespada/ranch-ui-kit/components"
)

const (
	// Speed is the release rate in runes per second.
	Speed = 180
	// Window is how many trailing runes stay mid-fade, the kit default.
	Window = components.DefaultWindow
	// SettleMs is how long the newest runes fade after they arrive.
	SettleMs = Window * 1000 / Speed
	// MaxPending bounds the FIFO in runes: a burst past this is released at
	// once so the row never falls far behind the model.
	MaxPending = 1024
)

// State is one row's streaming source: every rune received, the prefix
// released to the kit, the runes still queued, and when the last release
// happened. It lives in a ranch.Store, so every read and write is safe without
// a lock of our own.
type State struct {
	store *ranch.Store[snapshot]
}

// snapshot is the store value a frame reads.
type snapshot struct {
	// Full is every rune received so far.
	Full string
	// Shown is the prefix released to the kit.
	Shown string
	// Pending is the FIFO of runes waiting to be released.
	Pending []rune
	// At is when the last release happened, the start of the fade.
	At time.Time
	// Rev changes on every change, so a frame compares in O(1).
	Rev uint64
}

// NewState returns an empty source.
func NewState() *State {
	return &State{store: ranch.NewStore(snapshot{})}
}

// Set records the row's source. A growing suffix joins the FIFO; source that
// does not extend what the row holds restarts it.
func (s *State) Set(text string) {
	s.store.Update(func(st *snapshot) {
		if text == st.Full && st.Rev != 0 {
			return
		}
		grew := len(text) > len(st.Full) && st.Full != "" && text[:len(st.Full)] == st.Full
		if grew {
			st.Pending = append(st.Pending, []rune(text[len(st.Full):])...)
		} else {
			st.Shown = ""
			st.Pending = append(st.Pending[:0], []rune(text)...)
			st.At = time.Time{}
		}
		st.Full = text
		if over := len(st.Pending) - MaxPending; over > 0 {
			st.Shown += string(st.Pending[:over])
			st.Pending = st.Pending[over:]
		}
		// At starts the stream clock once and then only moves on a release, so
		// arriving deltas do not restart the fade before it finishes.
		if st.At.IsZero() {
			st.At = time.Now()
		}
		st.Rev++
	})
}

// All releases every queued rune at once, used when the row settles.
func (s *State) All() {
	s.store.Update(func(st *snapshot) {
		if len(st.Pending) == 0 {
			return
		}
		st.Shown += string(st.Pending)
		st.Pending = st.Pending[:0]
		st.At = time.Now()
		st.Rev++
	})
}

// Release moves the runes the stream clock has reached by now into Shown and
// reports whether anything moved.
func (s *State) Release(now time.Time) bool {
	moved := false
	s.store.Update(func(st *snapshot) {
		if len(st.Pending) == 0 {
			return
		}
		n := int(now.Sub(st.At) * Speed / time.Second)
		if n < 1 {
			return
		}
		n = min(n, len(st.Pending))
		st.Shown += string(st.Pending[:n])
		st.Pending = st.Pending[n:]
		st.At = now
		st.Rev++
		moved = true
	})
	return moved
}

// StreamMs reports how long the FIFO takes to drain at Speed plus the settle
// window, so the frame clock stays active until the last rune is released and
// fades.
func (s *State) StreamMs() int {
	st := s.store.Get()
	return len(st.Pending)*1000/Speed + SettleMs
}

// Markdown is a ranch.Component that draws one row's markdown through the
// kit. Build it once and keep it for the row's life: the kit owns a worker
// and a snapshot store that must survive across frames.
type Markdown struct {
	State   *State
	Colors  uikit.Colors
	Width   int
	Animate bool

	doc components.Markdown
}

// Render implements ranch.Component.
func (m *Markdown) Render() ranch.Element {
	// Select the revision alone: it is one comparable number, so a store
	// change that does not move it skips the frame. Selecting the whole
	// snapshot would be volatile (it holds a time.Time and a slice) and draw
	// every frame the store changed.
	ranch.Use(m.State.store, func(s *snapshot) uint64 { return s.Rev })
	snap := m.State.store.Get()
	m.doc.Style = m.Colors.MarkdownStyle()
	if !m.Animate || snap.Full == "" {
		m.doc.Content = snap.Full
		if snap.Full == "" {
			return nil
		}
		return m.doc.Static(m.Width)
	}
	m.doc.Content = snap.Shown
	if snap.Shown == "" && len(snap.Pending) == 0 {
		return m.doc.Static(m.Width)
	}
	return &components.Tick{
		Start:   snap.At,
		UntilMs: m.State.StreamMs(),
		Build: func(tMs int) ranch.Element {
			m.State.Release(time.Now())
			return m.doc.Live(m.Width, tMs, Speed)
		},
	}
}
