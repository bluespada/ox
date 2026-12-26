// Package markdown wraps the ranch-ui-kit Markdown component for one transcript
// row. The kit owns parsing, syntax highlighting, the streaming reveal, and
// the animations. This package only buffers arriving chunks in a FIFO, derives
// the stream duration from that buffer, and drives the kit with a Tick.
package markdown

import (
	"time"

	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"
	"github.com/bluespada/ranch-ui-kit/components"
)

const (
	// Speed is the stream rate in runes per second.
	Speed = 180
	// Window is how many trailing runes stay mid-fade, the kit default.
	Window = components.DefaultWindow
	// SettleMs is how long the newest runes fade after they arrive.
	SettleMs = Window * 1000 / Speed
)

// State is one row's streaming source: the arriving chunks in FIFO order, the
// text formed by them, and the stream start time. The FIFO's rune count is
// what pre-calculates the animation duration.
type State struct {
	store *ranch.Store[snapshot]
}

type snapshot struct {
	Full    string
	Chunks  []string
	Runes   int
	Start   time.Time
	Rev     uint64
}

// NewState returns an empty source.
func NewState() *State {
	return &State{store: ranch.NewStore(snapshot{})}
}

// Set records the row's source. A growing suffix joins the FIFO; source that
// does not extend what the row holds starts a new stream.
func (s *State) Set(text string) {
	if cur := s.store.Get(); cur.Full == text && cur.Rev != 0 {
		return
	}
	s.store.Update(func(st *snapshot) {
		if text == st.Full && st.Rev != 0 {
			return
		}
		grew := len(text) > len(st.Full) && st.Full != "" && text[:len(st.Full)] == st.Full
		if grew {
			delta := text[len(st.Full):]
			st.Chunks = append(st.Chunks, delta)
			st.Runes += len([]rune(delta))
			if len(st.Chunks) == 1 || st.Start.IsZero() {
				st.Start = time.Now()
			}
		} else {
			st.Chunks = []string{text}
			st.Runes = len([]rune(text))
			st.Start = time.Now()
		}
		st.Full = text
		st.Rev++
	})
}

// All drops the queued chunks so a settled row draws statically through the
// kit without waiting for the stream clock.
func (s *State) All() {
	if cur := s.store.Get(); len(cur.Chunks) == 0 && cur.Runes == 0 {
		return
	}
	s.store.Update(func(st *snapshot) {
		if len(st.Chunks) == 0 && st.Runes == 0 {
			return
		}
		st.Chunks = nil
		st.Runes = 0
		st.Rev++
	})
}

// StreamMs reports how long the FIFO takes to reveal at Speed plus the kit's
// settle window. It is the pre-calculated UntilMs for the kit's Tick.
func (s *State) StreamMs() int {
	st := s.store.Get()
	runes := st.Runes
	if runes == 0 {
		runes = len([]rune(st.Full))
	}
	return (runes + Window) * 1000 / Speed
}

// Markdown is a ranch.Component that draws one row's markdown through the kit.
// Build it once and keep it for the row's life: the kit owns a worker and a
// snapshot store that must survive across frames.
type Markdown struct {
	State   *State
	Colors  uikit.Colors
	Width   int
	Animate bool

	doc components.Markdown
}

// Render implements ranch.Component by selecting the revision, handing the
// buffered source to the kit, and letting Tick drive the kit's Frame.
func (m *Markdown) Render() ranch.Element {
	ranch.Use(m.State.store, func(s *snapshot) uint64 { return s.Rev })
	snap := m.State.store.Get()
	m.doc.Style = m.Colors.MarkdownStyle()
	m.doc.Content = snap.Full
	if snap.Full == "" {
		return nil
	}
	if !m.Animate || len(snap.Chunks) == 0 {
		return m.doc.Static(m.Width)
	}
	width := m.Width
	return &components.Tick{
		Start:   snap.Start,
		UntilMs: m.State.StreamMs(),
		Build: func(tMs int) ranch.Element {
			return m.doc.Frame(width, tMs, Speed)
		},
	}
}
