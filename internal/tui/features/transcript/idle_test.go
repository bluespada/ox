package transcript

import (
	"testing"

	"github.com/bluespada/ranch"
	"github.com/bluespada/ranch-ui-kit/components"

	"github.com/bluespada/ox/internal/tui/state"
)

// Contract: an inline transcript whose last assistant entry is pending but
// whose turn is idle must not animate. A pending row once kept a Tick alive
// with no UntilMs, so ranch drew frames forever at MaxFPS.
func TestShouldNotAnimateInlineTranscriptWhenTurnIsIdle(t *testing.T) {
	store := state.New(state.State{Inline: true})
	state.AddEntry(store, state.Entry{Role: state.RoleAssistant, Text: "left behind", Pending: true})
	c := New(store, nil)
	if _, animated := c.Render().(*components.Tick); animated {
		t.Fatal("Render returned a Tick while the turn is idle, want a still element")
	}
}

// Contract: the other side — a pending row during a running turn still
// animates so the stream keeps its frame clock.
func TestShouldAnimateInlineTranscriptWhenTurnIsBusy(t *testing.T) {
	store := state.New(state.State{Inline: true})
	store.Update(func(st *state.State) { st.Status.Busy = true })
	state.AddEntry(store, state.Entry{Role: state.RoleAssistant, Text: "streaming", Pending: true})
	c := New(store, nil)
	if _, animated := c.Render().(*components.Tick); !animated {
		t.Fatal("Render returned a still element while the turn is busy, want a Tick")
	}
}

// Contract: inline rows go through the element cache, so a settled row is
// built once and reused across frames.
func TestShouldCacheInlineRowsAcrossFrames(t *testing.T) {
	store := state.New(state.State{Inline: true})
	state.AddEntry(store, state.Entry{Role: state.RoleUser, Text: "question"})
	state.AddEntry(store, state.Entry{Role: state.RoleAssistant, Text: "answer"})
	c := New(store, nil)
	_ = c.Render()
	if len(c.cache) != 2 {
		t.Fatalf("cache size = %d, want 2 inline rows cached", len(c.cache))
	}
	sentinel := &ranch.Box{}
	c.cache[1] = rowElement{key: c.cache[1].key, element: sentinel}
	state.SetDraft(store, "typing")
	_ = c.Render()
	if c.cache[1].element != sentinel {
		t.Fatal("inline row was rebuilt after an unrelated state change, want the cached element")
	}
}
