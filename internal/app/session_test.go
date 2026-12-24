package app

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/bluespada/ox/internal/config"
	"github.com/bluespada/ox/internal/core/agent"
	"github.com/bluespada/ox/internal/schema/events/payload"
	"github.com/bluespada/ox/internal/schema/transport"
	"github.com/bluespada/ox/internal/tui/state"
)

// newTestController builds a controller over an App with no bus. Each test
// replaces the turn with c.setTurn and its own fake.
func newTestController() (controller *turnController, store *state.Store) {
	initial := state.New(state.State{})
	c := newTurnController(context.Background(), &App{}, initial)
	return c, initial
}

// settle waits until the controller's actor applied every message sent
// before it, so the test can observe effects that are applied asynchronously.
func settle(c *turnController) { c.control.State(func(agent.State) {}) }

func waitIdle(t *testing.T, c *turnController) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if !c.Busy() {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("controller never became idle")
}

// cancelableStream blocks in Next until its context ends.
type cancelableStream struct{ ctx context.Context }

func (s *cancelableStream) Next() (transport.Event, error) {
	<-s.ctx.Done()
	return transport.Event{}, s.ctx.Err()
}

func (s *cancelableStream) Close() error { return nil }

func TestShouldStartTurnWhenSubmitWhileIdle(t *testing.T) {
	started := make(chan string, 1)
	release := make(chan struct{})
	c, store := newTestController()
	c.setTurn(func(_ context.Context, prompt string, _ agent.Hooks) error {
		started <- prompt
		<-release
		return nil
	})
	c.submit("hello")
	if got := <-started; got != "hello" {
		t.Fatalf("started = %q, want hello", got)
	}
	if !store.Get().Status.Busy {
		t.Fatal("busy = false, want true during the turn")
	}
	if len(store.Get().Queue) != 0 {
		t.Fatalf("queue = %+v, want empty for an idle submit", store.Get().Queue)
	}
	close(release)
	waitIdle(t, c)
}

func TestShouldQueueSteerWhenSubmitWhileBusy(t *testing.T) {
	release := make(chan struct{})
	c, store := newTestController()
	c.setTurn(func(_ context.Context, _ string, _ agent.Hooks) error {
		<-release
		return nil
	})
	c.submit("first")
	c.submit("second")
	settle(c)
	if got := store.Get().Queue; len(got) != 1 || got[0].Text != "second" || got[0].Mode != payload.ModeSteer {
		t.Fatalf("queue = %+v, want [second steer]", got)
	}
	if got := c.control.Queue().Steering().Len(); got != 1 {
		t.Fatalf("steering queue len = %d, want 1", got)
	}
	if got := c.control.Queue().FollowUp().Len(); got != 0 {
		t.Fatalf("follow-up queue len = %d, want 0", got)
	}
	close(release)
	waitIdle(t, c)
}

func TestShouldQueueFollowUpWhenSubmitWithFollowUpModeWhileBusy(t *testing.T) {
	release := make(chan struct{})
	c, store := newTestController()
	c.setTurn(func(_ context.Context, _ string, _ agent.Hooks) error {
		<-release
		return nil
	})
	c.submit("first")
	c.control.Enqueue("later", payload.ModeFollowUp)
	settle(c)
	if got := store.Get().Queue; len(got) != 1 || got[0].Mode != payload.ModeFollowUp {
		t.Fatalf("queue = %+v, want [later followup]", got)
	}
	if got := c.control.Queue().FollowUp().Len(); got != 1 {
		t.Fatalf("follow-up queue len = %d, want 1", got)
	}
	close(release)
	waitIdle(t, c)
}

func TestShouldRecordNoteWhenQueueRejectsOversizeMessage(t *testing.T) {
	release := make(chan struct{})
	started := make(chan struct{})
	a := &App{snapshot: &config.Snapshot{Settings: &config.Settings{Queue: &config.Queue{MaxItems: 4, MaxItemBytes: 3}}}}
	store := state.New(state.State{})
	c := newTurnController(context.Background(), a, store)
	var once sync.Once
	c.setTurn(func(_ context.Context, _ string, _ agent.Hooks) error {
		once.Do(func() { close(started) })
		<-release
		return nil
	})
	c.submit("first")
	<-started
	c.submit("too long")
	settle(c)
	entries := store.Get().Entries
	last := entries[len(entries)-1]
	if last.Role != state.RoleSystem || last.Text != "message is too large to queue" {
		t.Fatalf("last entry = %+v, want system note about size", last)
	}
	if len(store.Get().Queue) != 0 {
		t.Fatalf("queue = %+v, want empty after rejection", store.Get().Queue)
	}
	close(release)
	waitIdle(t, c)
}

func TestShouldCancelRunningTurnWhenCancel(t *testing.T) {
	c, _ := newTestController()
	started := make(chan struct{}, 1)
	c.setTurn(func(ctx context.Context, _ string, hooks agent.Hooks) error {
		a := agent.New("test", agent.Options{})
		hooks.OnAgent(a)
		stream := func(sctx context.Context, _ *transport.Request) (transport.Stream, error) {
			started <- struct{}{}
			return &cancelableStream{ctx: sctx}, nil
		}
		_, err := a.Run(ctx, stream, &transport.Request{}, nil)
		return err
	})
	c.submit("first")
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("stream never started")
	}
	c.cancel()
	waitIdle(t, c)
}

func TestShouldReturnQueuedItemsToDraftWhenCancel(t *testing.T) {
	c, store := newTestController()
	release := make(chan struct{})
	started := make(chan struct{})
	c.setTurn(func(_ context.Context, _ string, _ agent.Hooks) error {
		close(started)
		<-release
		return nil
	})
	c.submit("first")
	<-started
	c.submit("second")
	c.control.Enqueue("third", payload.ModeFollowUp)

	c.cancel()

	if got := store.Get().Draft; got != "second\nthird" {
		t.Fatalf("draft = %q, want second\nthird", got)
	}
	if got := store.Get().Queue; len(got) != 0 {
		t.Fatalf("queue = %+v, want empty after cancel", got)
	}
	if c.control.Queue().Steering().Len() != 0 || c.control.Queue().FollowUp().Len() != 0 {
		t.Fatalf("backing queues = %d/%d, want 0/0", c.control.Queue().Steering().Len(), c.control.Queue().FollowUp().Len())
	}
	close(release)
	waitIdle(t, c)
}

func TestShouldStartNextTurnWhenFollowUpQueuedAtTurnEnd(t *testing.T) {
	prompts := make(chan string, 2)
	release := make(chan struct{})
	c, _ := newTestController()
	c.setTurn(func(_ context.Context, prompt string, _ agent.Hooks) error {
		prompts <- prompt
		if prompt == "first" {
			<-release
		}
		return nil
	})
	c.submit("first")
	if got := <-prompts; got != "first" {
		t.Fatalf("first prompt = %q, want first", got)
	}
	c.control.Enqueue("next", payload.ModeFollowUp)
	close(release)
	select {
	case got := <-prompts:
		if got != "next" {
			t.Fatalf("second prompt = %q, want next", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("follow-up turn never started")
	}
	waitIdle(t, c)
}

func TestShouldReturnLeftoversToDraftWhenTurnFails(t *testing.T) {
	release := make(chan struct{})
	started := make(chan struct{})
	c, store := newTestController()
	c.setTurn(func(_ context.Context, _ string, _ agent.Hooks) error {
		close(started)
		<-release
		return errors.New("boom")
	})
	c.submit("first")
	<-started
	c.submit("left over")
	close(release)
	waitIdle(t, c)
	if got := store.Get().Draft; got != "left over" {
		t.Fatalf("draft = %q, want left over", got)
	}
}

func TestShouldDeliverQueuedMessageIntoTranscriptWhenAgentDelivers(t *testing.T) {
	release := make(chan struct{})
	started := make(chan struct{})
	c, store := newTestController()
	c.setTurn(func(_ context.Context, _ string, hooks agent.Hooks) error {
		close(started)
		<-release
		hooks.OnDelivered("steer", "second")
		return nil
	})
	c.submit("first")
	<-started
	c.submit("second")
	close(release)
	waitIdle(t, c)
	entries := store.Get().Entries
	found := false
	for _, entry := range entries {
		if entry.Role == state.RoleUser && entry.Text == "second" {
			found = true
		}
	}
	if !found {
		t.Fatalf("entries = %+v, want a user entry for the delivered steer", entries)
	}
	if len(store.Get().Queue) != 0 {
		t.Fatalf("queue = %+v, want empty after delivery", store.Get().Queue)
	}
}

func TestShouldUseConfiguredQueueModesAndLimitsWhenControllerBuilt(t *testing.T) {
	store := state.New(state.State{})
	a := &App{snapshot: &config.Snapshot{Settings: &config.Settings{Queue: &config.Queue{
		SteeringMode: config.QueueAll,
		FollowUpMode: config.QueueOneAtATime,
		MaxItems:     2,
		MaxItemBytes: 16,
		MaxBytes:     32,
	}}}}
	c := newTurnController(context.Background(), a, store)
	if err := c.control.Queue().Steering().Enqueue("a"); err != nil {
		t.Fatalf("steering Enqueue error = %v", err)
	}
	if err := c.control.Queue().Steering().Enqueue("b"); err != nil {
		t.Fatalf("steering Enqueue error = %v", err)
	}
	if err := c.control.Queue().Steering().Enqueue("c"); !errors.Is(err, agent.ErrQueueFull) {
		t.Fatalf("third steering Enqueue error = %v, want ErrQueueFull", err)
	}
	if got := c.control.Queue().Steering().Drain(); len(got) != 2 {
		t.Fatalf("steering Drain = %v, want both items under all mode", got)
	}
	if err := c.control.Queue().FollowUp().Enqueue("12345678901234567"); !errors.Is(err, agent.ErrMessageTooLarge) {
		t.Fatalf("oversize follow-up Enqueue error = %v, want ErrMessageTooLarge", err)
	}
}

func TestShouldNoteQueueFullWhenQueueRejectsAtLimit(t *testing.T) {
	release := make(chan struct{})
	started := make(chan struct{})
	a := &App{snapshot: &config.Snapshot{Settings: &config.Settings{Queue: &config.Queue{MaxItems: 1}}}}
	store := state.New(state.State{})
	c := newTurnController(context.Background(), a, store)
	var once sync.Once
	c.setTurn(func(_ context.Context, _ string, _ agent.Hooks) error {
		once.Do(func() { close(started) })
		<-release
		return nil
	})
	c.submit("first")
	<-started
	c.submit("one")
	c.submit("two")
	settle(c)
	entries := store.Get().Entries
	last := entries[len(entries)-1]
	if last.Role != state.RoleSystem || last.Text != "queue is full" {
		t.Fatalf("last entry = %+v, want system note queue is full", last)
	}
	close(release)
	waitIdle(t, c)
}

func TestShouldReportEmptyFlushWhenQueueIsEmpty(t *testing.T) {
	c, _ := newTestController()
	if text, ok := c.flush(); ok || text != "" {
		t.Fatalf("flush = %q/%v, want empty/false", text, ok)
	}
}
