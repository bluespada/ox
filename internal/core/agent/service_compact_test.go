package agent

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/bluespada/ox/internal/core/sessions"
	"github.com/bluespada/ox/internal/protocol"
)

// The worker owns the session store: a manual compaction queued while a turn
// streams must wait for that turn to cancel and commit, then run on the same
// worker. These tests prove the ordering through the event stream.

func TestShouldCancelTheRunningTurnThenRunCompactionWhenCompactTurnIsCalled(t *testing.T) {
	events := make(chan protocol.TurnEvent, 32)
	opened := make(chan struct{})
	compacted := make(chan string, 1)
	svc := NewService(context.Background(), ServiceOptions{
		ID:   "session-1",
		Emit: func(ev protocol.TurnEvent) { events <- ev },
		Setup: func() (TurnSetup, error) {
			return TurnSetup{Stream: func(ctx context.Context, _ *protocol.Request) (protocol.Stream, error) {
				close(opened)
				return cancelStream{ctx: ctx}, nil
			}}, nil
		},
		CompactRun: func(_ context.Context, _ *sessions.Store, reason, instructions string) (sessions.CompactionResult, error) {
			compacted <- reason + "/" + instructions
			return sessions.CompactionResult{Summary: "summary"}, nil
		},
	})
	defer svc.Close()
	if _, err := svc.Submit("first"); err != nil {
		t.Fatalf("Submit() error = %v", err)
	}
	<-opened

	done := make(chan error, 1)
	go func() {
		_, err := svc.CompactTurn(context.Background(), "focus")
		done <- err
	}()
	deadline := time.After(2 * time.Second)
	for {
		select {
		case ev := <-events:
			if ev.Topic == protocol.TopicTurnCanceled {
				goto canceled
			}
		case <-deadline:
			t.Fatal("turn was never canceled")
		}
	}
canceled:
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("CompactTurn() error = %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("CompactTurn() did not finish after the turn canceled")
	}
	if got := <-compacted; got != "manual/focus" {
		t.Fatalf("compaction reason/instructions = %q, want manual/focus", got)
	}
}

func TestShouldReturnErrServiceClosedWhenCompactTurnIsCalledAfterClose(t *testing.T) {
	svc := NewService(context.Background(), ServiceOptions{ID: "session-1"})
	svc.Close()

	_, err := svc.CompactTurn(context.Background(), "")

	if !errors.Is(err, ErrServiceClosed) {
		t.Fatalf("CompactTurn() error = %v, want ErrServiceClosed", err)
	}
}

func TestShouldReportErrCompactionUnavailableWhenNoRunnerIsWired(t *testing.T) {
	svc := NewService(context.Background(), ServiceOptions{ID: "session-1"})
	defer svc.Close()

	_, err := svc.CompactTurn(context.Background(), "")

	if !errors.Is(err, ErrCompactionUnavailable) {
		t.Fatalf("CompactTurn() error = %v, want ErrCompactionUnavailable", err)
	}
}

func TestShouldReportErrCompactionRunningWhenASecondCompactionIsQueued(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	svc := NewService(context.Background(), ServiceOptions{
		ID: "session-1",
		CompactRun: func(context.Context, *sessions.Store, string, string) (sessions.CompactionResult, error) {
			close(entered)
			<-release
			return sessions.CompactionResult{}, nil
		},
	})
	defer svc.Close()
	first := make(chan error, 1)
	go func() {
		_, err := svc.CompactTurn(context.Background(), "")
		first <- err
	}()
	<-entered

	_, err := svc.CompactTurn(context.Background(), "")

	if !errors.Is(err, ErrCompactionRunning) {
		t.Fatalf("second CompactTurn() error = %v, want ErrCompactionRunning", err)
	}
	close(release)
	if err := <-first; err != nil {
		t.Fatalf("first CompactTurn() error = %v", err)
	}
}

func TestShouldAbortARunningCompactionWhenCancelIsCalled(t *testing.T) {
	started := make(chan struct{})
	aborted := make(chan error, 1)
	svc := NewService(context.Background(), ServiceOptions{
		ID: "session-1",
		CompactRun: func(ctx context.Context, _ *sessions.Store, _, _ string) (sessions.CompactionResult, error) {
			close(started)
			<-ctx.Done()
			aborted <- ctx.Err()
			return sessions.CompactionResult{}, ctx.Err()
		},
	})
	defer svc.Close()
	done := make(chan error, 1)
	go func() {
		_, err := svc.CompactTurn(context.Background(), "")
		done <- err
	}()
	<-started

	svc.Cancel()

	select {
	case err := <-aborted:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("compaction ctx error = %v, want context.Canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("compaction was not canceled")
	}
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("CompactTurn() error = %v, want context.Canceled", err)
	}
}
