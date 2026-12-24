package app

import (
	"context"
	"errors"
	"testing"

	"github.com/bluespada/ox/internal/schema/events/payload"
)

func TestShouldRejectSecondCompactionWhenOneIsInFlight(t *testing.T) {
	a, _, _ := newCompactionApp(t, completionsSSE)
	seedLongMessages(t, a, 2)
	if !a.compacting.CompareAndSwap(false, true) {
		t.Fatal("compacting = true before the test, want it clear")
	}
	_, err := a.compactActiveSession(context.Background(), payload.ReasonManual)
	if !errors.Is(err, ErrCompactionRunning) {
		t.Fatalf("compactActiveSession() error = %v, want ErrCompactionRunning", err)
	}
	if !a.compacting.Load() {
		t.Fatal("compacting = false after the rejected call, want the in-flight owner untouched")
	}
	a.compacting.Store(false)
	if _, err := a.compactActiveSession(context.Background(), payload.ReasonManual); err != nil {
		t.Fatalf("compactActiveSession() after release error = %v, want success", err)
	}
	if a.compacting.Load() {
		t.Fatal("compacting = true after a finished compaction, want it cleared")
	}
}

func TestShouldReportCompactionErrorWhenSecondSessionAttemptOverlaps(t *testing.T) {
	a, _, seen := newCompactionApp(t, completionsSSE)
	seedLongMessages(t, a, 2)
	a.compacting.Store(true)
	a.compactSession(context.Background(), payload.ReasonManual)
	ev := <-seen
	if ev.Type != "app.session_compact_error" || ev.Error != ErrCompactionRunning.Error() {
		t.Fatalf("event = %+v, want the in-flight refusal reported", ev)
	}
	a.compacting.Store(false)
}
