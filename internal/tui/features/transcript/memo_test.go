package transcript

import (
	"testing"

	"github.com/bluespada/ranch"
	"github.com/bluespada/ranch-ui-kit"
	"github.com/bluespada/ox/internal/tui/state"
)

// Memo contract: itemList.Item returns the cached row element while the
// entry version, width, and settled state hold, so a frame that only changed
// unrelated state does not re-render markdown. A new entry version or a width
// change rebuilds. A pending (streaming) row is never cached because its
// markdown ages every frame.
//
// Observable: a counting row function records how many times the row was
// rendered; a cache hit must not call it.

const settledMarkdown = "answer\n\n- item a\n- item b\n\n" + "```go\nfunc f() {}\n```"

func settledEntries(t *testing.T, pending bool) []state.Entry {
	t.Helper()
	store := state.New(state.State{})
	state.AddEntry(store, state.Entry{Role: state.RoleAssistant, Text: settledMarkdown, Pending: pending})
	return store.Get().Entries
}

func memoItemList(t *testing.T, entries []state.Entry) (*itemList, *int) {
	t.Helper()
	colors := uikit.UseColors()
	items := make([]rowItem, len(entries))
	for i, e := range entries {
		items[i] = rowItem{index: i, entry: e}
	}
	renders := 0
	l := &itemList{
		items:   items,
		width:   80,
		heights: map[int]rowHeight{},
		cache:   map[int]rowElement{},
	}
	l.animate = true
	l.row = func(row rowItem) ranch.Element {
		renders++
		return rowFor(row.entry, colors, l.width, 0, l.animate)
	}
	return l, &renders
}

func TestShouldNotRenderAgainWhenSettledRowIsReused(t *testing.T) {
	l, renders := memoItemList(t, settledEntries(t, false))
	_ = l.Item(0)
	_ = l.Item(0)

	if *renders != 1 {
		t.Errorf("row renders = %d, want 1 (second Item reused the cached element)", *renders)
	}
}

func TestShouldRenderAgainWhenEntryVersionChanges(t *testing.T) {
	l, renders := memoItemList(t, settledEntries(t, false))
	_ = l.Item(0)
	l.items[0].entry = settledEntries(t, false)[0]
	_ = l.Item(0)

	if *renders != 2 {
		t.Errorf("row renders = %d, want 2 (new entry version rebuilt the row)", *renders)
	}
}

func TestShouldRenderAgainWhenWidthChanges(t *testing.T) {
	l, renders := memoItemList(t, settledEntries(t, false))
	_ = l.Item(0)
	l.width = 40
	_ = l.Item(0)

	if *renders != 2 {
		t.Errorf("row renders = %d, want 2 (new width rebuilt the row)", *renders)
	}
}

func TestShouldRenderPendingRowEveryCall(t *testing.T) {
	l, renders := memoItemList(t, settledEntries(t, true))
	_ = l.Item(0)
	_ = l.Item(0)

	if *renders != 2 {
		t.Errorf("row renders = %d, want 2 (a pending row is never cached)", *renders)
	}
}
