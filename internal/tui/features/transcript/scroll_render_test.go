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

// TestShouldReuseRowHeightsWhenUnrelatedStateChanges proves selector
// granularity: an edit to the composer draft does not re-measure transcript
// rows, because the cached height per entry version survives the frame.
func TestShouldReuseRowHeightsWhenUnrelatedStateChanges(t *testing.T) {
	store := state.New(state.State{})
	manyEntries(store)
	c := New(store, nil)
	first := renderTranscript(t, c)
	before := len(c.heights)
	if before == 0 {
		t.Fatal("heights = 0, want every visible row measured once")
	}
	// One runtime at a time: the first must stop before the second renders
	// the same component.
	first.Close()
	state.SetDraft(store, "typing in the composer")
	renderTranscript(t, c)
	if after := len(c.heights); after != before {
		t.Fatalf("heights = %d, want %d: a draft edit re-measured rows", after, before)
	}
}

func TestShouldBoundHeightCacheWhileStreaming(t *testing.T) {
	store := state.New(state.State{})
	state.AddEntry(store, state.Entry{Role: state.RoleUser, Text: "hello"})
	state.AddEntry(store, state.Entry{Role: state.RoleAssistant, Text: "stream", Pending: true})
	c := New(store, nil)
	for range 100 {
		h := renderTranscript(t, c)
		h.Close()
		state.AssistantDelta(store, " more")
	}
	h := renderTranscript(t, c)
	h.Close()
	if got := len(c.heights); got != 2 {
		t.Fatalf("heights = %d, want 2: one per entry after streaming", got)
	}
}

func TestShouldClearHeightCacheWhenTranscriptCleared(t *testing.T) {
	store := state.New(state.State{})
	manyEntries(store)
	c := New(store, nil)
	renderTranscript(t, c).Close()
	state.ClearTranscript(store)
	renderTranscript(t, c).Close()
	if got := len(c.heights); got != 0 {
		t.Fatalf("heights = %d, want 0 after clearing the transcript", got)
	}
}

func TestShouldRenderFollowEndWhenContentGrowsWhilePinned(t *testing.T) {
	store := state.New(state.State{})
	manyEntries(store)
	c := New(store, nil)
	first := renderTranscript(t, c)

	before := c.offset.Get()
	if before == 0 {
		t.Fatalf("offset = %d, want the transcript scrolled to the end", before)
	}
	// One runtime at a time: the first must stop before the second renders
	// the same component.
	first.Close()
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
	c := New(store, nil)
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
	c := New(store, nil)
	h := renderTranscript(t, c)

	h.Wheel(-4)
	h.Wheel(50) // scroll back to the end
	state.AddEntry(store, state.Entry{Role: state.RoleAssistant, Text: "answer 13\nline two\nline three"})

	if !h.WaitText("answer 13") {
		t.Fatalf("screen = %q, want the newest answer visible after returning to the end", h.Text())
	}
}

// TestShouldRenderStreamingAnswer proves the virtual list still paints while
// an assistant answer is pending and animating.
func TestShouldRenderStreamingAnswer(t *testing.T) {
	store := state.New(state.State{})
	state.AddEntry(store, state.Entry{Role: state.RoleUser, Text: "hello question"})
	state.AddEntry(store, state.Entry{Role: state.RoleAssistant, Text: "streaming answer", Pending: true})
	c := New(store, nil)
	h := renderTranscript(t, c)
	text := h.Text()
	if !strings.Contains(text, "hello question") || !strings.Contains(text, "streaming") {
		t.Fatalf("screen = %q, want the prompt and the streaming answer", text)
	}
}

// TestShouldRenderGapBetweenRows proves rows keep the one-line gap on the
// alternate screen and inline.
func TestShouldRenderGapBetweenRows(t *testing.T) {
	check := func(t *testing.T, text string) {
		t.Helper()
		first := strings.Index(text, "first")
		second := strings.Index(text, "second")
		if first < 0 || second < 0 || first > second {
			t.Fatalf("screen = %q, want both rows", text)
		}
		if !strings.Contains(text[first:second], "\n\n") {
			t.Fatalf("screen = %q, want a blank line between rows", text)
		}
	}
	alt := state.New(state.State{})
	state.AddEntry(alt, state.Entry{Role: state.RoleUser, Text: "first"})
	state.AddEntry(alt, state.Entry{Role: state.RoleAssistant, Text: "second"})
	check(t, renderTranscript(t, New(alt, nil)).Text())

	inline := state.New(state.State{Inline: true})
	state.AddEntry(inline, state.Entry{Role: state.RoleUser, Text: "first"})
	state.AddEntry(inline, state.Entry{Role: state.RoleAssistant, Text: "second"})
	h := rentest.Render(t, New(inline, nil), rentest.Size{Width: 60, Height: 20})
	t.Cleanup(h.Close)
	check(t, h.Text())
}
