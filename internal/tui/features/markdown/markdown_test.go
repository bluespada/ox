package markdown

import (
	"strings"
	"testing"
	"time"

	"github.com/bluespada/ranch"
	"github.com/bluespada/ranch/pkg/rentest"
	uikit "github.com/bluespada/ranch-ui-kit"
	"github.com/bluespada/ranch-ui-kit/components"
)

// Contract: the FIFO releases queued runes at Speed, never the whole burst at
// once, and the release clock only moves when runes are released.
func TestShouldReleaseQueuedRunesAtSpeed(t *testing.T) {
	s := NewState()
	s.Set(strings.Repeat("a", 100))
	time.Sleep(100 * time.Millisecond)
	s.Release(time.Now())
	st := s.store.Get()
	if len(st.Shown) == 0 {
		t.Fatal("Shown is empty after 100ms at Speed, want released runes")
	}
	if len(st.Pending) == 0 {
		t.Fatalf("Pending = 0 after one release, want the FIFO still holding the rest")
	}
	if len(st.Shown) >= 100 {
		t.Fatalf("Shown = %d runes, want a partial release", len(st.Shown))
	}
}

// Contract: the FIFO is bounded, so a burst larger than MaxPending releases the
// excess at once instead of keeping it all queued.
func TestShouldBoundThePendingFIFO(t *testing.T) {
	s := NewState()
	s.Set(strings.Repeat("x", MaxPending*2))
	st := s.store.Get()
	if len(st.Pending) > MaxPending {
		t.Fatalf("Pending = %d runes, want at most %d", len(st.Pending), MaxPending)
	}
}

// Contract: a growing source appends to the FIFO without restarting the
// release clock; a replacement resets it.
func TestShouldKeepClockOnGrowthAndResetOnReplacement(t *testing.T) {
	s := NewState()
	s.Set("one")
	first := s.store.Get().At
	time.Sleep(10 * time.Millisecond)
	s.Set("one two")
	if !s.store.Get().At.Equal(first) {
		t.Fatal("At moved on a growing source, want the release clock kept")
	}
	s.Set("different")
	if s.store.Get().At.Equal(first) {
		t.Fatal("At held on a replacement source, want the release clock reset")
	}
}

// Contract: all releases every queued rune at once, so a settled row never
// drops text the model already sent.
func TestShouldReleaseEverythingOnAll(t *testing.T) {
	s := NewState()
	want := strings.Repeat("y", 300)
	s.Set(want)
	s.All()
	st := s.store.Get()
	if st.Shown != want || len(st.Pending) != 0 {
		t.Fatalf("Shown = %d pending = %d, want all %d released", len(st.Shown), len(st.Pending), len(want))
	}
}

// Contract: a still Markdown draws the whole source and a streaming one puts
// the kit's Live call behind a bounded Tick.
func TestShouldDrawStaticWhenStillAndTickWhenStreaming(t *testing.T) {
	s := NewState()
	s.Set("# heading\n\n- a\n- b")
	m := &Markdown{State: s, Colors: uikit.UseColors(), Width: 50}
	if el := m.Render(); el == nil {
		t.Fatal("Render() = nil, want the still document")
	}
	m.Animate = true
	el := m.Render()
	if _, ok := el.(*components.Tick); !ok {
		t.Fatalf("Render() = %T, want *components.Tick while streaming", el)
	}
}

type probe struct {
	m    *Markdown
	seen int
}

func (p *probe) Render() ranch.Element {
	p.m.Colors = uikit.UseColors()
	return p.m.Render()
}

// Contract: a streaming row draws through the kit under a real frame loop,
// with pacing runes showing before the whole burst lands.
func TestShouldRenderStreamingThroughTheFrameLoop(t *testing.T) {
	s := NewState()
	s.Set(strings.Repeat("word ", 40))
	p := &probe{m: &Markdown{State: s, Width: 50, Animate: true}}
	h := rentest.Render(t, p, rentest.Size{Width: 60, Height: 10})
	defer h.Close()
	if !h.WaitText("word") {
		t.Fatalf("screen = %q, want the first released runes drawn", h.Text())
	}
}
