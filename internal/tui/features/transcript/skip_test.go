package transcript

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/bluespada/ranch"
	"github.com/bluespada/ranch/pkg/rentest"

	"github.com/bluespada/ox/internal/tui/state"
)

// countingComponent wraps a component and counts how many times Render ran.
type countingComponent struct {
	child   ranch.Component
	renders atomic.Int64
}

func (c *countingComponent) Render() ranch.Element {
	c.renders.Add(1)
	return c.child.Render()
}

// Contract: a state update that does not touch the transcript entries must
// let ranch skip the frame, so transcript.Render keeps its count. The entries
// selector clones a slice of state.Entry; a field ranch cannot snapshot makes
// that read volatile and every store change draws a transcript frame.
func TestShouldSkipTranscriptRenderWhenUnrelatedStateChanges(t *testing.T) {
	store := state.New(state.State{})
	manyEntries(store)
	c := &countingComponent{child: New(store, nil)}
	h := rentest.Render(t, c, rentest.Size{Width: 60, Height: 12})
	defer h.Close()
	time.Sleep(80 * time.Millisecond)
	base := c.renders.Load()
	state.SetDraft(store, "typing in the composer")
	time.Sleep(120 * time.Millisecond)
	if got := c.renders.Load(); got != base {
		t.Fatalf("transcript renders = %d, want %d: a draft edit re-rendered the transcript", got, base)
	}
}

// Contract: the other side — an entry change must still draw the transcript.
func TestShouldRenderTranscriptWhenEntryChanges(t *testing.T) {
	store := state.New(state.State{})
	manyEntries(store)
	c := &countingComponent{child: New(store, nil)}
	h := rentest.Render(t, c, rentest.Size{Width: 60, Height: 12})
	defer h.Close()
	time.Sleep(80 * time.Millisecond)
	base := c.renders.Load()
	state.AddEntry(store, state.Entry{Role: state.RoleUser, Text: "new prompt"})
	time.Sleep(120 * time.Millisecond)
	if got := c.renders.Load(); got == base {
		t.Fatalf("transcript renders = %d, want more than %d after an entry was added", got, base)
	}
}
