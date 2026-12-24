package agent

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/bluespada/ox/internal/schema/events"
	"github.com/bluespada/ox/internal/schema/transport"
)

type observedCall struct {
	kind string
	text string
	mode string
}

type recordingObserver struct {
	mu    sync.Mutex
	calls []observedCall
}

func (o *recordingObserver) add(kind, text, mode string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.calls = append(o.calls, observedCall{kind: kind, text: text, mode: mode})
}

func (o *recordingObserver) Submitted(prompt string)         { o.add("submitted", prompt, "") }
func (o *recordingObserver) Enqueued(text, mode string)      { o.add("enqueued", text, mode) }
func (o *recordingObserver) Delivered(text string)           { o.add("delivered", text, "") }
func (o *recordingObserver) Noted(text string)               { o.add("noted", text, "") }
func (o *recordingObserver) QueueCleared()                   { o.add("queue-cleared", "", "") }
func (o *recordingObserver) DraftAppend(text string)         { o.add("draft-append", text, "") }
func (o *recordingObserver) Usage(_ *transport.Usage, _ int) { o.add("usage", "", "") }

func (o *recordingObserver) find(kind string) []observedCall {
	o.mu.Lock()
	defer o.mu.Unlock()
	var out []observedCall
	for _, call := range o.calls {
		if call.kind == kind {
			out = append(out, call)
		}
	}
	return out
}

type recordedEvent struct {
	name string
	ev   QueueEvent
}

type eventLog struct {
	mu  sync.Mutex
	evs []recordedEvent
}

func (l *eventLog) all() []recordedEvent {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]recordedEvent(nil), l.evs...)
}

func (l *eventLog) emit(name string, event any) {
	l.mu.Lock()
	l.evs = append(l.evs, recordedEvent{name: name, ev: event.(QueueEvent)})
	l.mu.Unlock()
}

func newTestController(t *testing.T) (*Controller, *recordingObserver, *eventLog) {
	t.Helper()
	obs := &recordingObserver{}
	events := &eventLog{}
	c := NewController(ControllerOptions{
		Context: context.Background(),
		Observe: obs,
		Emit:    events.emit,
	})
	t.Cleanup(c.Close)
	return c, obs, events
}

func newLimitedController(t *testing.T, maxItems, maxItemBytes int) (*Controller, *recordingObserver, *eventLog) {
	t.Helper()
	obs := &recordingObserver{}
	events := &eventLog{}
	queue := NewOrderedQueue(QueueOneAtATime, QueueOneAtATime, maxItems, maxItemBytes, 0)
	c := NewController(ControllerOptions{
		Context: context.Background(),
		Queue:   queue,
		Observe: obs,
		Emit:    events.emit,
	})
	t.Cleanup(c.Close)
	return c, obs, events
}

func TestShouldStartTurnWhenSubmittedWhileIdle(t *testing.T) {
	c, obs, _ := newTestController(t)
	started := make(chan string, 1)
	release := make(chan struct{})
	c.setTurn(func(_ context.Context, prompt string, _ Hooks) error {
		started <- prompt
		<-release
		return nil
	})

	c.Submit("hello")

	if got := <-started; got != "hello" {
		t.Fatalf("started = %q, want hello", got)
	}
	if !c.Busy() {
		t.Fatal("Busy() = false during the turn, want true")
	}
	if got := obs.find("submitted"); len(got) != 1 || got[0].text != "hello" {
		t.Fatalf("submitted calls = %+v, want one for hello", got)
	}
	close(release)
	waitIdle(t, c)
}

// settle waits until the actor applied every message sent before it, so a
// test can observe effects queued by earlier calls.
func settle(c *Controller) {
	_ = read(c.actor, func(*State) {})
}

func TestShouldQueueSteerWhenSubmittedWhileBusy(t *testing.T) {
	c, obs, evs := newTestController(t)
	release := make(chan struct{})
	started := make(chan struct{})
	var once sync.Once
	c.setTurn(func(_ context.Context, _ string, _ Hooks) error {
		once.Do(func() { close(started) })
		<-release
		return nil
	})
	c.Submit("first")
	<-started

	c.Submit("second")
	settle(c)

	if got := c.Queue().Steering().Len(); got != 1 {
		t.Fatalf("steering len = %d, want 1", got)
	}
	if got := c.Queue().Len(); got != 1 {
		t.Fatalf("ordered len = %d, want 1", got)
	}
	if got := obs.find("enqueued"); len(got) != 1 || got[0].text != "second" || got[0].mode != ModeSteer {
		t.Fatalf("enqueued calls = %+v, want one for second/steer", got)
	}
	if all := evs.all(); len(all) < 1 || all[0].name != events.EventInputSubmit {
		t.Fatalf("first event = %+v, want input_submit", all)
	}
	close(release)
	waitIdle(t, c)
}

func TestShouldNoteReasonWhenQueueRejectsMessage(t *testing.T) {
	c, obs, _ := newLimitedController(t, 1, 0)
	release := make(chan struct{})
	started := make(chan struct{})
	var once sync.Once
	c.setTurn(func(_ context.Context, _ string, _ Hooks) error {
		once.Do(func() { close(started) })
		<-release
		return nil
	})
	c.Submit("first")
	<-started
	c.Submit("one")
	c.Submit("two")
	settle(c)

	noted := obs.find("noted")
	if len(noted) != 1 || noted[0].text != "queue is full" {
		t.Fatalf("noted calls = %+v, want one for queue is full", noted)
	}
	if got := c.Queue().Len(); got != 1 {
		t.Fatalf("ordered len = %d, want 1 after the rejected message", got)
	}
	close(release)
	waitIdle(t, c)
}

func TestShouldNoteReasonWhenQueueRejectsOversizeMessage(t *testing.T) {
	c, obs, _ := newLimitedController(t, 4, 2)

	c.Enqueue("too long", ModeSteer)
	settle(c)

	noted := obs.find("noted")
	if len(noted) != 1 || noted[0].text != "message is too large to queue" {
		t.Fatalf("noted calls = %+v, want one for message too large", noted)
	}
}

func TestShouldReturnQueuedMessagesToDraftWhenTurnFails(t *testing.T) {
	c, obs, _ := newTestController(t)
	release := make(chan struct{})
	started := make(chan struct{})
	var once sync.Once
	c.setTurn(func(_ context.Context, _ string, _ Hooks) error {
		once.Do(func() { close(started) })
		<-release
		return errors.New("boom")
	})
	c.Submit("first")
	<-started
	c.Submit("left over")
	close(release)
	waitIdle(t, c)

	appended := obs.find("draft-append")
	if len(appended) != 1 || appended[0].text != "left over" {
		t.Fatalf("draft appends = %+v, want one for left over", appended)
	}
}

func TestShouldStartNextTurnWhenFollowUpQueuedAfterCleanTurn(t *testing.T) {
	c, obs, _ := newTestController(t)
	prompts := make(chan string, 2)
	release := make(chan struct{})
	c.setTurn(func(_ context.Context, prompt string, _ Hooks) error {
		prompts <- prompt
		if prompt == "first" {
			<-release
		}
		return nil
	})
	c.Submit("first")
	if got := <-prompts; got != "first" {
		t.Fatalf("first prompt = %q, want first", got)
	}
	c.Enqueue("next", ModeFollowUp)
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
	delivered := obs.find("delivered")
	if len(delivered) != 1 || delivered[0].text != "next" {
		t.Fatalf("delivered calls = %+v, want one for next", delivered)
	}
}

func TestShouldCancelCurrentAgentWhenCancelCalled(t *testing.T) {
	c, _, _ := newTestController(t)
	started := make(chan struct{}, 1)
	c.setTurn(func(ctx context.Context, _ string, hooks Hooks) error {
		a := New("a", Options{})
		hooks.OnAgent(a)
		stream := func(sctx context.Context, _ *transport.Request) (transport.Stream, error) {
			started <- struct{}{}
			return &cancelableStream{ctx: sctx}, nil
		}
		_, err := a.Run(ctx, stream, &transport.Request{}, nil)
		return err
	})
	c.Submit("first")
	<-started

	c.Cancel()

	waitIdle(t, c)
}

func TestShouldReturnEmptyFromFlushWhenQueueEmpty(t *testing.T) {
	c, _, _ := newTestController(t)

	text, ok := c.Flush()

	if ok || text != "" {
		t.Fatalf("Flush() = %q, %v, want empty/false", text, ok)
	}
}

func TestShouldJoinQueuedMessagesOldestFirstWhenFlushed(t *testing.T) {
	c, obs, _ := newTestController(t)
	release := make(chan struct{})
	started := make(chan struct{})
	var once sync.Once
	c.setTurn(func(_ context.Context, _ string, _ Hooks) error {
		once.Do(func() { close(started) })
		<-release
		return nil
	})
	c.Submit("first")
	<-started
	c.Submit("second")
	c.Enqueue("third", ModeFollowUp)

	text, ok := c.Flush()

	if !ok || text != `second
third` {
		t.Fatalf("Flush() = %q/%v, want second\\nthird/true", text, ok)
	}
	settle(c)
	if got := c.Queue().Len(); got != 0 {
		t.Fatalf("queue len after Flush = %d, want 0", got)
	}
	if got := obs.find("queue-cleared"); len(got) != 1 {
		t.Fatalf("queue-cleared calls = %+v, want one", got)
	}
	close(release)
	waitIdle(t, c)
}

func TestShouldSkipTurnStartWhenGateRefuses(t *testing.T) {
	c, obs, _ := newTestController(t)
	c.setGate(func() bool { return false })

	c.Submit("hello")

	if c.Busy() {
		t.Fatal("Busy() = true when the gate refused, want false")
	}
	if got := obs.find("enqueued"); len(got) != 1 || got[0].text != "hello" {
		t.Fatalf("enqueued calls = %+v, want hello queued after the gate refused", got)
	}
}

func TestShouldKeepTurnBusyWhileMessagesArriveConcurrently(t *testing.T) {
	c, _, _ := newTestController(t)
	release := make(chan struct{})
	started := make(chan struct{})
	var once sync.Once
	c.setTurn(func(_ context.Context, _ string, _ Hooks) error {
		once.Do(func() { close(started) })
		<-release
		return nil
	})
	c.Submit("first")
	<-started

	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			c.Submit("m" + string(rune('a'+i)))
			c.Queue().Len()
			_, _ = c.Flush()
		}(i)
	}
	wg.Wait()
	close(release)
	waitIdle(t, c)
}

func TestShouldStopOwnerGoroutineWhenClosed(t *testing.T) {
	c := NewController(ControllerOptions{Context: context.Background()})
	done := make(chan struct{})
	go func() {
		_ = c.Run(context.Background())
		close(done)
	}()
	c.Close()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("owner loop never exited after Close")
	}
	if c.Busy() {
		t.Fatal("Busy() after Close = true, want the state frozen idle")
	}
}

// cancelableStream blocks in Next until its context ends.
type cancelableStream struct{ ctx context.Context }

func (s *cancelableStream) Next() (transport.Event, error) {
	<-s.ctx.Done()
	return transport.Event{}, s.ctx.Err()
}

func (s *cancelableStream) Close() error { return nil }

func waitIdle(t *testing.T, c *Controller) {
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
