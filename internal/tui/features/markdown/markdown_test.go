package markdown

import (
	"strings"
	"testing"

	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"
	"github.com/bluespada/ranch-ui-kit/components"
)

// Contract: growing text appends chunks to the FIFO and adds their runes to
// the pre-calculated stream time; a replacement starts a new FIFO.
func TestShouldAccumulateChunksInTheFIFO(t *testing.T) {
	s := NewState()
	s.Set("one")
	first := s.StreamMs()
	s.Set("one two")
	second := s.store.Get()
	if len(second.Chunks) != 2 || second.Runes != len([]rune("one two")) {
		t.Fatalf("chunks = %q runes = %d, want two chunks and %d runes", second.Chunks, second.Runes, len([]rune("one two")))
	}
	if s.StreamMs() <= first {
		t.Fatalf("StreamMs after growth = %d, want more than %d", s.StreamMs(), first)
	}
	s.Set("different")
	third := s.store.Get()
	if len(third.Chunks) != 1 || third.Chunks[0] != "different" {
		t.Fatalf("chunks = %q, want the replacement as a fresh FIFO", third.Chunks)
	}
}

// Contract: StreamMs pre-calculates the stream time from the buffered runes
// and the kit's fade window, the same formula the kit uses for its stream.
func TestShouldPrecalculateStreamTimeFromFIFO(t *testing.T) {
	s := NewState()
	s.Set(strings.Repeat("a", 100))
	want := (100 + Window) * 1000 / Speed
	if got := s.StreamMs(); got != want {
		t.Fatalf("StreamMs() = %d, want %d", got, want)
	}
}

// Contract: All clears the FIFO so a settled row draws through the kit's
// static path instead of holding the stream clock.
func TestShouldClearFIFOTimeOnAll(t *testing.T) {
	s := NewState()
	s.Set("some text")
	s.All()
	st := s.store.Get()
	if len(st.Chunks) != 0 || st.Runes != 0 {
		t.Fatalf("chunks = %q runes = %d, want the FIFO cleared", st.Chunks, st.Runes)
	}
}

// Contract: a still Markdown draws the whole source and a streaming one puts
// the kit's Frame behind a bounded Tick with the pre-calculated duration.
func TestShouldDrawStaticWhenStillAndTickWhenStreaming(t *testing.T) {
	s := NewState()
	s.Set("# heading\n\n- a\n- b")
	m := &Markdown{State: s, Colors: uikit.UseColors(), Width: 50}
	if el := m.Render(); el == nil {
		t.Fatal("Render() = nil, want the still document")
	}
	m.Animate = true
	el := m.Render()
	tick, ok := el.(*components.Tick)
	if !ok {
		t.Fatalf("Render() = %T, want *components.Tick while streaming", el)
	}
	if tick.UntilMs != s.StreamMs() {
		t.Fatalf("UntilMs = %d, want the pre-calculated %d", tick.UntilMs, s.StreamMs())
	}
}

type probe struct {
	m *Markdown
}

func (p *probe) Render() ranch.Element {
	p.m.Colors = uikit.UseColors()
	return p.m.Render()
}
