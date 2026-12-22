package transcript

import (
	"fmt"
	"strings"
	"testing"

	"github.com/bluespada/ranch"
	"github.com/bluespada/ranch/pkg/rentest"

	"github.com/bluespada/ox/internal/tui/state"
)

// altScreen binds the component to a fixed viewport height the way the shell
// does on the alternate screen, so the transcript scrolls inside its view.
type altScreen struct {
	child  ranch.Component
	height int
}

func (a altScreen) Render() ranch.Element {
	return ranch.Box{
		Style:    ranch.BoxStyle{Flex: ranch.StyleFlexCol, Height: a.height},
		Children: []ranch.Element{a.child.Render()},
	}
}

func manyEntries(store *state.Store) {
	state.AddEntry(store, state.Entry{Role: state.RoleUser, Text: "first"})
	for i := range 12 {
		state.AddEntry(store, state.Entry{
			Role: state.RoleAssistant,
			Text: fmt.Sprintf("answer %d\nline two\nline three", i),
		})
	}
}

func renderTranscript(t *testing.T, c *Component) *rentest.Handle {
	t.Helper()
	h := rentest.Render(t, altScreen{child: c, height: 12}, rentest.Size{Width: 60, Height: 12})
	t.Cleanup(h.Close)
	return h
}

func TestShouldRenderFollowEndWhenContentGrowsWhilePinned(t *testing.T) {
	store := state.New(state.State{})
	manyEntries(store)
	c := &Component{Store: store, Chrome: func() int { return 0 }}
	renderTranscript(t, c)

	before := c.offset.Get()
	if before == 0 {
		t.Fatalf("offset = %d, want the transcript scrolled to the end", before)
	}
	state.AddEntry(store, state.Entry{Role: state.RoleAssistant, Text: "answer 13\nline two\nline three\nline four"})
	// Let the frame after the update settle.
	h := renderTranscript(t, c)
	if got := c.offset.Get(); got <= before {
		t.Fatalf("offset = %d, want it past %d after growth at the end", got, before)
	}
	t.Logf("offset=%d end? text=%q", c.offset.Get(), h.Text())
	if !strings.Contains(h.Text(), "answer 13") {
		t.Fatalf("screen = %q, want newest answer visible while following", h.Text())
	}
}

func TestShouldRenderKeepScrollWhenUserScrollsUpWhileContentGrows(t *testing.T) {
	store := state.New(state.State{})
	manyEntries(store)
	c := &Component{Store: store, Chrome: func() int { return 0 }}
	h := renderTranscript(t, c)

	end := c.offset.Get()
	h.Wheel(-4)
	scrolled := c.offset.Get()
	if scrolled == end {
		t.Fatalf("offset = %d, want the wheel to move the view off the end %d", scrolled, end)
	}
	textBefore := h.Text()

	// Stream more lines in while the user reads higher up.
	state.AddEntry(store, state.Entry{Role: state.RoleAssistant, Text: "answer 13\nline two\nline three"})
	h.Wheel(0)

	if got := c.offset.Get(); got != scrolled {
		t.Fatalf("offset = %d, want %d kept while scrolled up", got, scrolled)
	}
	if got := h.Text(); got != textBefore {
		t.Fatalf("screen changed while scrolled up:\n%s", got)
	}
}

func TestShouldRenderResumeFollowingWhenUserScrollsBackToEnd(t *testing.T) {
	store := state.New(state.State{})
	manyEntries(store)
	c := &Component{Store: store, Chrome: func() int { return 0 }}
	h := renderTranscript(t, c)

	h.Wheel(-4)
	h.Wheel(50) // scroll back to the end
	state.AddEntry(store, state.Entry{Role: state.RoleAssistant, Text: "answer 13\nline two\nline three"})

	if !h.WaitText("answer 13") {
		t.Fatalf("screen = %q, want the newest answer visible after returning to the end", h.Text())
	}
}
