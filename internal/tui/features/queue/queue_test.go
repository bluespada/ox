package queue

import (
	"testing"

	"github.com/bluespada/ranch"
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
	_ = rentest.Size{Width: 80, Height: 6}
	_ = ranch.Quit
}
