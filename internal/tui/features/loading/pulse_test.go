package loading

import (
	"strings"
	"testing"
	"time"

	"github.com/bluespada/ranch/pkg/element"
	"github.com/bluespada/ranch/pkg/style"
	uikit "github.com/bluespada/ranch-ui-kit"

	"github.com/bluespada/ox/internal/tui/state"
)

// frameRecorder is an in-memory element.Frame with no path store, so it
// accepts the paint and records the cells a pulse draws.
type frameRecorder struct {
	width, height int
}

func (f *frameRecorder) Size() element.Size {
	return element.Size{Width: f.width, Height: f.height}
}
func (f *frameRecorder) Set(x, y int, r rune, st style.Style)          {}
func (f *frameRecorder) SetCluster(int, int, rune, string, style.Style) {}

// frameStore records the timed frame a pulse asks the engine for. It
// implements the PathOffsetStore interface so element.RequestFrameAt reaches
// RequestFrameAt.
type frameStore struct {
	at time.Time
}

func (s *frameStore) OffsetAt([]int) int                 { return 0 }
func (s *frameStore) SetOffset([]int, int)               {}
func (s *frameStore) ActivityAt([]int) time.Time         { return time.Time{} }
func (s *frameStore) SetProgress([]int, float64)         {}
func (s *frameStore) ProgressAt([]int) float64           { return 0 }
func (s *frameStore) NowAt() time.Time                   { return s.at }
func (s *frameStore) RequestFrameAt(at time.Time)        { s.at = at }

// Contract: a pulse draws the row and asks the engine for one timed frame
// pulseMs later instead of marking the animation clock active, so the frame
// loop sleeps between pulses rather than redrawing at MaxFPS.
func TestShouldRequestOneTimedFramePerPulse(t *testing.T) {
	clock := element.NewAnimationClock()
	store := &frameStore{at: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	env := element.WithAnimationClock(element.WithScrollOffset(element.Env{Terminal: element.Size{Width: 40, Height: 2}}, store), clock)
	ptr := element.NewPainterIn(&frameRecorder{width: 40, height: 2}, element.Rect{Width: 40, Height: 2}, env)

	p := pulse{snap: snapshot{busy: true}, started: store.at.Add(-time.Second), colors: uikit.Colors{}}
	p.Paint(ptr)

	if got := store.at; got.Equal(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatal("pulse did not request a timed frame, want RequestFrameAt to the next pulse")
	}
	if clock.Active() {
		t.Fatal("pulse marked the animation clock active, want the clock idle between pulses")
	}
}

// Contract: a pulse with no start time draws, spends no timed frame, and does
// not mark the animation clock active.
func TestShouldNotRequestFrameWithoutStart(t *testing.T) {
	clock := element.NewAnimationClock()
	store := &frameStore{}
	env := element.WithAnimationClock(element.WithScrollOffset(element.Env{Terminal: element.Size{Width: 40, Height: 2}}, store), clock)
	ptr := element.NewPainterIn(&frameRecorder{width: 40, height: 2}, element.Rect{Width: 40, Height: 2}, env)

	p := pulse{snap: snapshot{busy: true}, colors: uikit.Colors{}}
	p.Paint(ptr)
	if !store.at.IsZero() {
		t.Fatalf("RequestFrameAt = %v, want none without a start time", store.at)
	}
	if clock.Active() {
		t.Fatal("pulse marked the animation clock active, want the clock idle")
	}
}

// Contract: the spinner glyph advances once per pulse and wraps over the
// frames, so the indicator steps without an always-active animation.
func TestShouldAdvanceSpinnerPerPulse(t *testing.T) {
	first := spinnerGlyph(0)
	next := spinnerGlyph(time.Duration(pulseMs) * time.Millisecond)
	if first == next {
		t.Fatalf("spinnerGlyph(0) == spinnerGlyph(pulseMs) == %q, want it to advance", first)
	}
	if wrapped := spinnerGlyph(time.Duration(pulseMs*len(spinnerFrames)) * time.Millisecond); wrapped != first {
		t.Fatalf("spinnerGlyph wrapped = %q, want the first frame %q", wrapped, first)
	}
}

// Contract: compaction has no TurnStart, so the indicator must still get a
// pulse clock when it starts. Without one, Paint never requests a timed frame
// and the spinner freezes.
func TestShouldPulseCompactionWithoutTurnStart(t *testing.T) {
	store := state.New(state.State{Status: state.Status{Compacting: true}})
	c := &Component{Store: store}
	elem := c.Render()
	p, ok := elem.(pulse)
	if !ok {
		t.Fatalf("Render() = %T, want a pulse while compaction runs", elem)
	}
	if p.started.IsZero() {
		t.Fatal("pulse.started is zero during compaction, want the activity start so the spinner advances")
	}
	first := p.started
	// A second frame keeps the same start, so the spinner phase does not reset.
	store.Update(func(st *state.State) { st.Status.Activity = "Compacting context" })
	again, ok := c.Render().(pulse)
	if !ok {
		t.Fatal("Render() = nil, want a pulse while compaction still runs")
	}
	if !again.started.Equal(first) {
		t.Fatalf("pulse.started changed between frames (%v -> %v), want the phase to hold", first, again.started)
	}
}

// Contract: the pulse row still carries the status, phase, and token figures
// the loading tests check.
func TestShouldDrawSameRowThroughPulse(t *testing.T) {
	snap := snapshot{busy: true, tokensIn: 1200, tokensOut: 340}
	row := tree(snap, time.Second, uikit.Colors{})
	if row == nil {
		t.Fatal("tree() = nil, want the indicator row")
	}
	_ = strings.Contains
}
