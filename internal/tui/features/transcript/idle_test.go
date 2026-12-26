package transcript

import (
	"testing"

	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"
	"github.com/bluespada/ranch-ui-kit/components"

	"github.com/bluespada/ox/internal/tui/state"
)

// Contract: a pending assistant row renders on the frame clock through
// components.Tick only while the turn runs, so a pending entry left behind by
// an idle turn cannot keep the frame clock alive.
func TestShouldNotAnimatePendingRowWhenTurnIsIdle(t *testing.T) {
	store := state.New(state.State{})
	state.AddEntry(store, state.Entry{Role: state.RoleAssistant, Text: "left behind", Pending: true})
	c := New(store, nil)
	entry := store.Get().Entries[0]
	if _, animated := c.rowFor(rowItem{entry: entry}, uikit.UseColors(), 60, false).(*components.Tick); animated {
		t.Fatal("rowFor returned a Tick while the turn is idle, want a still element")
	}
}

// Contract: the other side — a pending row during a running turn animates so
// the stream keeps its frame clock.
func TestShouldAnimatePendingRowWhenTurnIsBusy(t *testing.T) {
	store := state.New(state.State{})
	state.AddEntry(store, state.Entry{Role: state.RoleAssistant, Text: "streaming", Pending: true})
	c := New(store, nil)
	entry := store.Get().Entries[0]
	if _, animated := c.rowFor(rowItem{entry: entry}, uikit.UseColors(), 60, true).(*components.Tick); !animated {
		t.Fatal("rowFor returned a still element while the turn is busy, want a Tick")
	}
}

// Contract: a settled non-markdown inline row is built once and reused across
// frames while its entry version and width hold.
func TestShouldCacheInlineUserRowAcrossFrames(t *testing.T) {
	store := state.New(state.State{Inline: true})
	state.AddEntry(store, state.Entry{Role: state.RoleUser, Text: "question"})
	c := New(store, nil)
	_ = c.Render()
	if len(c.cache) != 1 {
		t.Fatalf("cache size = %d, want 1 inline row cached", len(c.cache))
	}
	rev := store.Get().Entries[0].Rev
	sentinel := &ranch.Box{}
	c.cache[rev] = rowElement{key: c.cache[rev].key, element: sentinel}
	state.SetDraft(store, "typing")
	_ = c.Render()
	if c.cache[rev].element != sentinel {
		t.Fatal("inline row was rebuilt after an unrelated state change, want the cached element")
	}
}

// Contract: a markdown inline row is never element-cached, because the kit
// publishes its parsed snapshot from a worker after the frame that built the
// element would be frozen with the empty placeholder.
func TestShouldNotCacheInlineMarkdownRow(t *testing.T) {
	store := state.New(state.State{Inline: true})
	state.AddEntry(store, state.Entry{Role: state.RoleAssistant, Text: "answer"})
	c := New(store, nil)
	_ = c.Render()
	if len(c.cache) != 0 {
		t.Fatalf("cache size = %d, want 0 for a markdown row", len(c.cache))
	}
}
