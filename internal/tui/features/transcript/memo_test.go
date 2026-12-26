package transcript

import (
	"testing"

	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"
	"github.com/bluespada/ranch-ui-kit/components"

	"github.com/bluespada/ox/internal/tui/state"
)

// Memo contract: itemList.Item returns the cached row element while the entry
// version and width hold for a settled non-markdown row. A new entry version
// or a width change rebuilds. A pending row and a markdown row are never
// cached because their content can change with the frame.
//
// Observable: a counting row function records how many times the row was
// rendered; a cache hit must not call it.

func userEntry(t *testing.T, pending bool) []state.Entry {
	t.Helper()
	store := state.New(state.State{})
	state.AddEntry(store, state.Entry{Role: state.RoleUser, Text: "question", Pending: pending})
	return store.Get().Entries
}

func memoItemList(t *testing.T, entries []state.Entry) (*itemList, *int) {
	t.Helper()
	colors := uikit.UseColors()
	items := make([]rowItem, len(entries))
	for i, e := range entries {
		items[i] = rowItem{entry: e}
	}
	renders := 0
	l := &itemList{
		items:   items,
		width:   80,
		heights: map[uint64]rowHeight{},
		cache:   map[uint64]rowElement{},
		animate: true,
	}
	l.row = func(row rowItem) ranch.Element {
		renders++
		return rowFor(row.entry, &components.Markdown{Content: row.entry.Text, Style: colors.MarkdownStyle()}, colors, l.width, 0, l.animate)
	}
	return l, &renders
}

func TestShouldNotRenderAgainWhenSettledRowIsReused(t *testing.T) {
	l, renders := memoItemList(t, userEntry(t, false))
	_ = l.Item(0)
	_ = l.Item(0)

	if *renders != 1 {
		t.Errorf("row renders = %d, want 1 (second Item reused the cached element)", *renders)
	}
}

func TestShouldRenderAgainWhenEntryVersionChanges(t *testing.T) {
	l, renders := memoItemList(t, userEntry(t, false))
	_ = l.Item(0)
	l.items[0].entry = userEntry(t, false)[0]
	_ = l.Item(0)

	if *renders != 2 {
		t.Errorf("row renders = %d, want 2 (new entry version rebuilt the row)", *renders)
	}
}

func TestShouldRenderAgainWhenWidthChanges(t *testing.T) {
	l, renders := memoItemList(t, userEntry(t, false))
	_ = l.Item(0)
	l.width = 40
	_ = l.Item(0)

	if *renders != 2 {
		t.Errorf("row renders = %d, want 2 (new width rebuilt the row)", *renders)
	}
}

func TestShouldRenderPendingRowEveryCall(t *testing.T) {
	l, renders := memoItemList(t, userEntry(t, true))
	_ = l.Item(0)
	_ = l.Item(0)

	if *renders != 2 {
		t.Errorf("row renders = %d, want 2 (a pending row is never cached)", *renders)
	}
}

func TestShouldRenderMarkdownRowEveryCall(t *testing.T) {
	store := state.New(state.State{})
	state.AddEntry(store, state.Entry{Role: state.RoleAssistant, Text: "answer"})
	l, renders := memoItemList(t, store.Get().Entries)
	_ = l.Item(0)
	_ = l.Item(0)

	if *renders != 2 {
		t.Errorf("row renders = %d, want 2 (a markdown row is never cached)", *renders)
	}
}
