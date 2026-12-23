package queue

import (
	"strings"
	"testing"

	"github.com/bluespada/ranch/pkg/rentest"

	"github.com/bluespada/ox/internal/tui/state"
)

func TestShouldRenderNothingWhenQueueEmpty(t *testing.T) {
	store := state.New(state.State{})
	c := &Component{Store: store}
	if got := c.Render(); got != nil {
		t.Fatalf("Render = %#v, want nil when the queue is empty", got)
	}
}

func TestShouldRenderModeTagWhenQueueNonEmpty(t *testing.T) {
	store := state.New(state.State{Queue: []state.Queued{
		{Text: "fix the test", Mode: "steer"},
		{Text: "then commit", Mode: "followup"},
	}})
	c := &Component{Store: store}
	el := c.Render()
	if el == nil {
		t.Fatal("Render = nil, want queue rows")
	}
	h := rentest.Render(t, c, rentest.Size{Width: 80, Height: 6})
	defer h.Close()
	if !strings.Contains(h.Text(), "fix the test") || !strings.Contains(h.Text(), "steer") {
		t.Fatalf("screen = %q, want the queued text with its steer tag", h.Text())
	}
	if !strings.Contains(h.Text(), "then commit") || !strings.Contains(h.Text(), "followup") {
		t.Fatalf("screen = %q, want the follow-up row with its tag", h.Text())
	}
}
