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
	guard := a.compactorGuard()
	if !guard.Reserve() {
		t.Fatal("compacting = true before the test, want it clear")
	}
	_, err := a.compactActiveSession(context.Background(), payload.ReasonManual)
	if !errors.Is(err, ErrCompactionRunning) {
		t.Fatalf("compactActiveSession() error = %v, want ErrCompactionRunning", err)
	}
	if !guard.Running() {
		t.Fatal("compacting = false after the rejected call, want the in-flight owner untouched")
	}
	guard.Release()
	if _, err := a.compactActiveSession(context.Background(), payload.ReasonManual); err != nil {
		t.Fatalf("compactActiveSession() after release error = %v, want success", err)
	}
	if guard.Running() {
		t.Fatal("compacting = true after a finished compaction, want it cleared")
	}
}

func TestShouldReportCompactionErrorWhenSecondSessionAttemptOverlaps(t *testing.T) {
	a, _, seen := newCompactionApp(t, completionsSSE)
	seedLongMessages(t, a, 2)
	guard := a.compactorGuard()
	guard.Reserve()
	a.compactSession(context.Background(), payload.ReasonManual)
	ev := <-seen
	if ev.Type != "app.session_compact_error" || ev.Error != ErrCompactionRunning.Error() {
		t.Fatalf("event = %+v, want the in-flight refusal reported", ev)
	}
	guard.Release()
}
