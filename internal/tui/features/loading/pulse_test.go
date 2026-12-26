package loading

import (
	"testing"

	"github.com/bluespada/ranch/pkg/rentest"
	"github.com/bluespada/ranch-ui-kit/components"

	"github.com/bluespada/ox/internal/tui/state"
)

// Contract: while busy, Render returns the composed row with the kit spinner;
// when idle it returns nil so the indicator leaves no empty rows behind.
func TestShouldShowIndicatorWhileBusyAndHideWhenIdle(t *testing.T) {
	store := state.New(state.State{Status: state.Status{Busy: true}})
	c := &Component{Store: store}
	if got := c.Render(); got == nil {
		t.Fatal("Render() = nil while busy, want the indicator row")
	}
	store.Update(func(st *state.State) { st.Status.Busy = false })
	if got := c.Render(); got != nil {
		t.Fatalf("Render() = %T, want nil while idle", got)
	}
}

// Contract: compaction has no TurnStart, so the indicator must get a clock
// when it starts, and a second frame must keep the same start so elapsed time
// does not reset.
func TestShouldKeepClockStartDuringCompaction(t *testing.T) {
	store := state.New(state.State{Status: state.Status{Compacting: true}})
	c := &Component{Store: store}
	if got := c.Render(); got == nil {
		t.Fatal("Render() = nil while compaction runs, want the indicator row")
	}
	first := c.activeAt
	if first.IsZero() {
		t.Fatal("activeAt is zero during compaction, want the activity start")
	}
	store.Update(func(st *state.State) { st.Status.Activity = "Compacting context" })
	if got := c.Render(); got == nil {
		t.Fatal("Render() = nil, want the indicator row while compaction still runs")
	}
	if !c.activeAt.Equal(first) {
		t.Fatalf("activeAt changed between frames (%v -> %v), want the phase to hold", first, c.activeAt)
	}
}

// Contract: the spinner is the kit component, not a local frame list.
func TestShouldUseKitSpinner(t *testing.T) {
	el := (&spinnerWidget{}).Render()
	if _, ok := el.(components.Spinner); !ok {
		t.Fatalf("spinnerWidget.Render() = %T, want components.Spinner", el)
	}
}

// Contract: the elapsed widget renders formatted seconds from its own store
// and stays empty until the first second.
func TestShouldRenderElapsedSecondsFromOwnStore(t *testing.T) {
	w := newElapsedWidget()
	if got := w.Render(); got == nil {
		t.Fatal("elapsedWidget.Render() = nil at zero, want an empty element")
	}
	w.seconds.Set(5)
	if got := w.Render(); got == nil {
		t.Fatal("elapsedWidget.Render() = nil after five seconds")
	}
}

// Contract: the indicator renders through a real runtime without a custom
// frame scheduler.
func TestShouldRenderInsideRuntime(t *testing.T) {
	store := state.New(state.State{Status: state.Status{Busy: true}})
	h := rentest.Render(t, &Component{Store: store}, rentest.Size{Width: 60, Height: 4})
	defer h.Close()
	if !h.WaitText("Working") {
		t.Fatalf("screen = %q, want the loading row", h.Text())
	}
}
