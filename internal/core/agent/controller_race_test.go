package agent

import (
	"context"
	"sync"
	"testing"
	"time"
)

func TestShouldApplyAllMessagesWhenConcurrentSubmitCancelReadRun(t *testing.T) {
	c, _, _ := newTestController(t)
	c.setTurn(func(_ context.Context, _ string, _ Hooks) error { return nil })

	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 250; i++ {
				c.Submit("m")
				_ = c.Busy()
				_, _ = c.Flush()
				if i%50 == 0 {
					c.Cancel()
				}
			}
		}()
	}
	wg.Wait()
	waitIdle(t, c)
}

func TestShouldObserveFinalStateWhenManySendsThenRead(t *testing.T) {
	c, _, _ := newTestController(t)
	for i := 0; i < 1000; i++ {
		c.send(SetModelMsg{Ref: "acme/fast"})
	}
	var got State
	c.State(func(s State) { got = s })

	if got.Model != "acme/fast" {
		t.Errorf("Model = %q, want acme/fast after 1000 ordered sends", got.Model)
	}
}

func TestShouldStopPromptlyWhenClosedWhileIdle(t *testing.T) {
	c, _, _ := newTestController(t)
	c.setTurn(func(_ context.Context, _ string, _ Hooks) error { return nil })
	c.Submit("hello")
	waitIdle(t, c)

	done := make(chan struct{})
	go func() {
		c.Close()
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Close never returned; the owner loop is stuck")
	}
}
