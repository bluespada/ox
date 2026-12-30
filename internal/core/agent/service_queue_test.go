package agent

import (
	"context"
	"errors"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/bluespada/ox/internal/core/sessions"
	"github.com/bluespada/ox/internal/protocol"
)

// eventRecorder records emitted turn events under a mutex so a test can poll for
// a topic without blocking the worker on a full channel.
type eventRecorder struct {
	mu  sync.Mutex
	evs []protocol.TurnEvent
}

func (l *eventRecorder) Emit(ev protocol.TurnEvent) { //nolint:gocritic // mirrors ServiceOptions.Emit
	l.mu.Lock()
	l.evs = append(l.evs, ev)
	l.mu.Unlock()
}

func (l *eventRecorder) count(topic protocol.Topic) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	n := 0
	for i := range l.evs {
		if l.evs[i].Topic == topic {
			n++
		}
	}
	return n
}

func (l *eventRecorder) last(topic protocol.Topic) (protocol.TurnEvent, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for i := len(l.evs) - 1; i >= 0; i-- {
		if l.evs[i].Topic == topic {
			return l.evs[i], true
		}
	}
	return protocol.TurnEvent{}, false
}

func waitForQueueItems(t *testing.T, log *eventRecorder, want int) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if ev, ok := log.last(protocol.TopicQueueState); ok && ev.Queue != nil && len(ev.Queue.Items) == want {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("no queue snapshot with %d items arrived", want)
}

// blockedTurn is a turn whose first provider request waits until release
// closes, so a test can observe the queue while the worker is busy. Later
// requests answer at once with a stop reply, which is where a steering prompt
// the test submitted mid-turn gets picked up.
type blockedTurn struct {
	opened  chan struct{}
	release chan struct{}
	openOne sync.Once
	relOne  sync.Once
}

func newBlockedTurn() *blockedTurn {
	return &blockedTurn{opened: make(chan struct{}), release: make(chan struct{})}
}

func (b *blockedTurn) releaseOnce() { b.relOne.Do(func() { close(b.release) }) }

func (b *blockedTurn) stream(ctx context.Context, _ *protocol.Request) (protocol.Stream, error) {
	first := false
	b.openOne.Do(func() { first = true; close(b.opened) })
	if !first {
		return &oneShotStream{events: []protocol.Event{
			{Type: protocol.EventDone, Message: &protocol.AssistantMessage{Text: "ok", StopReason: protocol.StopReasonStop}},
		}}, nil
	}
	return &waitStream{ctx: ctx, release: b.release}, nil
}

type oneShotStream struct {
	events []protocol.Event
	sent   bool
}

func (s *oneShotStream) Next() (protocol.Event, error) {
	if s.sent {
		return protocol.Event{}, io.EOF
	}
	s.sent = true
	return s.events[0], nil
}

func (*oneShotStream) Close() error { return nil }

type waitStream struct {
	ctx     context.Context
	release chan struct{}
	done    bool
}

// Next returns the done event once the release closes, then io.EOF, so the
// turn loop ends instead of rerunning the same done event.
func (s *waitStream) Next() (protocol.Event, error) {
	if s.done {
		return protocol.Event{}, io.EOF
	}
	select {
	case <-s.release:
		s.done = true
		return protocol.Event{Type: protocol.EventDone, Message: &protocol.AssistantMessage{Text: "ok", StopReason: protocol.StopReasonStop}}, nil
	case <-s.ctx.Done():
		return protocol.Event{}, s.ctx.Err()
	}
}

func (*waitStream) Close() error { return nil }

func TestShouldQueueAPromptSubmittedWhileATurnRuns(t *testing.T) {
	blocked := newBlockedTurn()
	log := &eventRecorder{}
	svc := NewService(context.Background(), ServiceOptions{
		ID:    "session-1",
		Emit:  log.Emit,
		Setup: func() (TurnSetup, error) { return TurnSetup{Stream: blocked.stream}, nil },
	})
	t.Cleanup(func() {
		blocked.releaseOnce()
		svc.Close()
	})
	if _, err := svc.Submit("first"); err != nil {
		t.Fatalf("Submit(first) error = %v", err)
	}
	<-blocked.opened
	if _, err := svc.Submit("second"); err != nil {
		t.Fatalf("Submit(second) error = %v", err)
	}
	if _, err := svc.Submit("third"); err != nil {
		t.Fatalf("Submit(third) error = %v", err)
	}

	if got := svc.Pending(); len(got) != 2 || got[0] != "second" || got[1] != "third" {
		t.Fatalf("Pending() = %v, want [second third]", got)
	}
	waitForQueueItems(t, log, 2)
	ev, _ := log.last(protocol.TopicQueueState)
	if ev.Queue.Items[0] != "second" || ev.Queue.Items[1] != "third" {
		t.Fatalf("queue snapshot = %v, want [second third]", ev.Queue.Items)
	}
}

func TestShouldSteerARunningTurnWithAQueuedPromptAtTheNextRequest(t *testing.T) {
	blocked := newBlockedTurn()
	log := &eventRecorder{}
	var mu sync.Mutex
	var requests []protocol.Request
	svc := NewService(context.Background(), ServiceOptions{
		ID:   "session-1",
		Emit: log.Emit,
		Setup: func() (TurnSetup, error) {
			return TurnSetup{Stream: func(ctx context.Context, req *protocol.Request) (protocol.Stream, error) {
				mu.Lock()
				copied := *req
				copied.Messages = append([]protocol.Message(nil), req.Messages...)
				requests = append(requests, copied)
				mu.Unlock()
				return blocked.stream(ctx, req)
			}}, nil
		},
	})
	t.Cleanup(func() {
		blocked.releaseOnce()
		svc.Close()
	})
	if _, err := svc.Submit("first"); err != nil {
		t.Fatalf("Submit(first) error = %v", err)
	}
	<-blocked.opened
	if _, err := svc.Submit("change course"); err != nil {
		t.Fatalf("Submit(change course) error = %v", err)
	}
	blocked.releaseOnce()

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(requests)
		mu.Unlock()
		if n == 2 {
			break
		}
		time.Sleep(time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(requests) != 2 {
		t.Fatalf("provider requests = %d, want the turn to make a second request with the steer", len(requests))
	}
	last := requests[1].Messages[len(requests[1].Messages)-1]
	if last.Role != protocol.RoleUser || last.Text != "change course" {
		t.Fatalf("second request last message = %+v, want the steered user prompt", last)
	}
	if log.count(protocol.TopicTurnStart) != 1 {
		t.Fatalf("turn starts = %d, want the steer inside the running turn", log.count(protocol.TopicTurnStart))
	}
	ev := waitForTopic(t, log, protocol.TopicUserMessage)
	if ev.Text != "change course" {
		t.Fatalf("user message = %q, want the steered prompt", ev.Text)
	}
	waitForQueueItems(t, log, 0)
}

func waitForTopic(t *testing.T, log *eventRecorder, topic protocol.Topic) protocol.TurnEvent {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if ev, ok := log.last(topic); ok {
			return ev
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("no %s event arrived", topic)
	return protocol.TurnEvent{}
}

func TestShouldReportErrQueueFullWhenPendingIsAtTheLimit(t *testing.T) {
	blocked := newBlockedTurn()
	svc := NewService(context.Background(), ServiceOptions{
		ID:    "session-1",
		Setup: func() (TurnSetup, error) { return TurnSetup{Stream: blocked.stream}, nil },
	})
	t.Cleanup(func() {
		blocked.releaseOnce()
		svc.Close()
	})
	if _, err := svc.Submit("first"); err != nil {
		t.Fatalf("Submit(first) error = %v", err)
	}
	<-blocked.opened
	for i := range maxPending {
		if _, err := svc.Submit("queued"); err != nil {
			t.Fatalf("Submit(%d) error = %v", i, err)
		}
	}

	_, err := svc.Submit("overflow")

	if !errors.Is(err, ErrQueueFull) {
		t.Fatalf("Submit(overflow) error = %v, want ErrQueueFull", err)
	}
}

func TestShouldDrainQueuedPromptsAndPublishAnEmptySnapshot(t *testing.T) {
	blocked := newBlockedTurn()
	log := &eventRecorder{}
	svc := NewService(context.Background(), ServiceOptions{
		ID:    "session-1",
		Emit:  log.Emit,
		Setup: func() (TurnSetup, error) { return TurnSetup{Stream: blocked.stream}, nil },
	})
	t.Cleanup(func() {
		blocked.releaseOnce()
		svc.Close()
	})
	if _, err := svc.Submit("first"); err != nil {
		t.Fatalf("Submit(first) error = %v", err)
	}
	<-blocked.opened
	if _, err := svc.Submit("second"); err != nil {
		t.Fatalf("Submit(second) error = %v", err)
	}
	if _, err := svc.Submit("third"); err != nil {
		t.Fatalf("Submit(third) error = %v", err)
	}
	waitForQueueItems(t, log, 2)

	got := svc.DrainPending()

	if got != "second\nthird" {
		t.Fatalf("DrainPending() = %q, want second and third joined oldest first", got)
	}
	if len(svc.Pending()) != 0 {
		t.Fatalf("Pending() = %v, want empty after a drain", svc.Pending())
	}
	ev, _ := log.last(protocol.TopicQueueState)
	if ev.Queue == nil || len(ev.Queue.Items) != 0 {
		t.Fatalf("last queue snapshot = %+v, want empty", ev.Queue)
	}
}

func TestShouldRunAutomaticCompactionBeforeTheNextPromptStartsANewTurn(t *testing.T) {
	blocked := newBlockedTurn()
	log := &eventRecorder{}
	compacted := make(chan string, 1)
	store := newCompactionStore(t)
	manager := NewSessionManager(SessionConfig{NoSession: true})
	manager.Adopt(store)
	svc := NewService(context.Background(), ServiceOptions{
		ID:         "session-1",
		Emit:       log.Emit,
		Sessions:   manager,
		CompactDue: func() bool { return true },
		CompactRun: func(_ context.Context, _ *sessions.Store, reason, _ string) (sessions.CompactionResult, error) {
			compacted <- reason
			return sessions.CompactionResult{}, nil
		},
		Setup: func() (TurnSetup, error) { return TurnSetup{Stream: blocked.stream}, nil },
	})
	t.Cleanup(func() {
		blocked.releaseOnce()
		svc.Close()
	})
	if _, err := svc.Submit("first"); err != nil {
		t.Fatalf("Submit(first) error = %v", err)
	}
	<-blocked.opened
	blocked.releaseOnce()
	waitForTopic(t, log, protocol.TopicTurnEnd)
	if _, err := svc.Submit("second"); err != nil {
		t.Fatalf("Submit(second) error = %v", err)
	}

	select {
	case got := <-compacted:
		if got != ReasonThreshold {
			t.Fatalf("compaction reason = %q, want %q", got, ReasonThreshold)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("automatic compaction never ran before the next prompt's turn")
	}
}
