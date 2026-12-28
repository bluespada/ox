package agent

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/bluespada/ox/internal/protocol"
)

// cancelStream blocks until its turn context ends, then reports the cancel as
// a stream error the way a provider stream does.
type cancelStream struct{ ctx context.Context }

func (s cancelStream) Next() (protocol.Event, error) {
	<-s.ctx.Done()
	return protocol.Event{}, s.ctx.Err()
}

func (cancelStream) Close() error { return nil }

func nextTurnEvent(t *testing.T, events <-chan protocol.TurnEvent) protocol.TurnEvent {
	t.Helper()
	select {
	case ev := <-events:
		return ev
	case <-time.After(time.Second):
		t.Fatal("no turn event arrived")
		return protocol.TurnEvent{}
	}
}

func TestShouldCancelTheRunningTurnAndKeepTheWorker(t *testing.T) {
	opened := make(chan struct{}, 1)
	events := make(chan protocol.TurnEvent, 16)
	script := &streamScript{events: [][]protocol.Event{{
		doneMessage(&protocol.AssistantMessage{Text: "ok", StopReason: protocol.StopReasonStop}),
	}}}
	turns := 0
	svc := NewService(context.Background(), ServiceOptions{
		ID:   "session-1",
		Emit: func(ev protocol.TurnEvent) { events <- ev },
		Setup: func() (TurnSetup, error) {
			turns++
			if turns == 1 {
				return TurnSetup{Stream: func(ctx context.Context, _ *protocol.Request) (protocol.Stream, error) {
					opened <- struct{}{}
					return cancelStream{ctx: ctx}, nil
				}}, nil
			}
			return TurnSetup{Stream: script.stream}, nil
		},
	})
	defer svc.Close()

	if _, err := svc.Submit("first"); err != nil {
		t.Fatalf("Submit() error = %v", err)
	}
	select {
	case <-opened:
	case <-time.After(time.Second):
		t.Fatal("provider stream never opened")
	}

	svc.Cancel()
	if ev := nextTurnEvent(t, events); ev.Topic != protocol.TopicTurnStart {
		t.Fatalf("event 0 topic = %q, want %q", ev.Topic, protocol.TopicTurnStart)
	}
	if ev := nextTurnEvent(t, events); ev.Topic != protocol.TopicTurnCanceled {
		t.Fatalf("event 1 topic = %q, want %q", ev.Topic, protocol.TopicTurnCanceled)
	}

	if _, err := svc.Submit("second"); err != nil {
		t.Fatalf("Submit() after cancel error = %v", err)
	}
	sawEnd := false
	for range 8 {
		ev := nextTurnEvent(t, events)
		if ev.Topic == protocol.TopicTurnEnd && ev.Error == "" {
			sawEnd = true
			break
		}
	}
	if !sawEnd {
		t.Fatal("second turn never ended cleanly; the worker did not survive the cancel")
	}
}

func TestShouldReportActiveTurnInTranscriptWhenTurnRuns(t *testing.T) {
	clock := durationTestClock()
	events := make(chan protocol.TurnEvent, 16)
	entered := make(chan struct{})
	release := make(chan struct{})
	script := &streamScript{events: [][]protocol.Event{{
		doneMessage(&protocol.AssistantMessage{Text: "ok", StopReason: protocol.StopReasonStop}),
	}}}
	svc := NewService(context.Background(), ServiceOptions{
		ID:   "session-1",
		Now:  clock.Now,
		Emit: func(ev protocol.TurnEvent) { events <- ev },
		Setup: func() (TurnSetup, error) {
			close(entered)
			<-release
			return TurnSetup{Stream: script.stream}, nil
		},
	})
	t.Cleanup(svc.Close)
	var releaseOnce sync.Once
	releaseTurn := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(releaseTurn)
	if _, err := svc.Submit("hi"); err != nil {
		t.Fatalf("Submit() error = %v", err)
	}
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("turn never reached setup")
	}

	view := svc.Transcript()

	if view.Turn == nil || view.Turn.Status != protocol.StatusWorking || view.Turn.StartedMs != clock.Now().UnixMilli() {
		t.Fatalf("turn status = %+v, want working started at %d", view.Turn, clock.Now().UnixMilli())
	}
	releaseTurn()
	waitTurnEvent(t, events, protocol.TopicTurnEnd)
	if view := svc.Transcript(); view.Turn != nil {
		t.Fatalf("turn status after turn end = %+v, want nil", view.Turn)
	}
}

func TestShouldIgnoreCancelWhileIdle(t *testing.T) {
	events := make(chan protocol.TurnEvent, 8)
	script := &streamScript{events: [][]protocol.Event{{
		doneMessage(&protocol.AssistantMessage{Text: "ok", StopReason: protocol.StopReasonStop}),
	}}}
	svc := NewService(context.Background(), ServiceOptions{
		ID:    "session-1",
		Emit:  func(ev protocol.TurnEvent) { events <- ev },
		Setup: func() (TurnSetup, error) { return TurnSetup{Stream: script.stream}, nil },
	})
	defer svc.Close()

	svc.Cancel()
	if _, err := svc.Submit("hi"); err != nil {
		t.Fatalf("Submit() error = %v", err)
	}
	if ev := nextTurnEvent(t, events); ev.Topic != protocol.TopicTurnStart {
		t.Fatalf("event 0 topic = %q, want %q", ev.Topic, protocol.TopicTurnStart)
	}
	for range 8 {
		ev := nextTurnEvent(t, events)
		if ev.Topic == protocol.TopicTurnCanceled {
			t.Fatalf("idle Cancel canceled the next turn: %+v", ev)
		}
		if ev.Topic == protocol.TopicTurnEnd {
			return
		}
	}
	t.Fatal("turn never ended")
}
