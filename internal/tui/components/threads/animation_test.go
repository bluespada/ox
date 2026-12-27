package threads

import (
	"testing"
	"time"
)

func TestShouldReadLiveTimesWhileTextStreams(t *testing.T) {
	pane := New(Item{Kind: KindAssistant, Text: "hello"})
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 50 {
			pane.AppendText(" more")
		}
	}()
	for {
		select {
		case <-done:
			return
		default:
			for _, at := range pane.liveTimes() {
				_ = at
			}
		}
	}
}

func TestShouldTickTheFadeClockOnlyWhileMarkdownSettles(t *testing.T) {
	pane := New()
	pane.AppendText("hello")
	if !pane.live.Get().Ticking {
		t.Fatal("Ticking = false, want the fade clock running after a stream delta")
	}
	before := pane.clock.Get()
	deadline := time.Now().Add(2 * time.Second)
	for pane.live.Get().Ticking && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if pane.live.Get().Ticking {
		t.Fatal("Ticking = true, want the fade clock stopped after the settle window")
	}
	if pane.clock.Get() <= before {
		t.Fatalf("clock = %d, want it advanced past %d while the fade ran", pane.clock.Get(), before)
	}
}
