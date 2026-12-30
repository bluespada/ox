package transport

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/bluespada/ox/internal/protocol"
)

func TestShouldDrainQueueThroughActionsRPC(t *testing.T) {
	fake := &fakeActions{drainedQueue: "first\nsecond"}
	dial := startActionsServer(t, fake)
	callCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	got, err := dial(callCtx).DrainQueue(callCtx, "session-1")

	if err != nil {
		t.Fatalf("DrainQueue() error = %v", err)
	}
	if fake.sessionID != "session-1" {
		t.Fatalf("server saw session = %q, want session-1", fake.sessionID)
	}
	if got != "first\nsecond" {
		t.Fatalf("DrainQueue() = %q, want the queued prompts joined", got)
	}
}

func TestShouldReportDrainQueueErrorFromTheServer(t *testing.T) {
	fake := &fakeActions{err: errors.New("unknown session")}
	dial := startActionsServer(t, fake)
	callCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	_, err := dial(callCtx).DrainQueue(callCtx, "session-1")

	if err == nil {
		t.Fatal("DrainQueue() error = nil, want the server error")
	}
}

func TestShouldCarryCompactionStatusAndQueueThroughTheTranscriptRPC(t *testing.T) {
	fake := &fakeActions{
		compaction: &protocol.CompactionStatus{Reason: "threshold", StartedMs: 1700000000000},
		queue:      []string{"second", "third"},
	}
	dial := startActionsServer(t, fake)
	callCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	view, err := dial(callCtx).Transcript(callCtx, "session-1")

	if err != nil {
		t.Fatalf("Transcript() error = %v", err)
	}
	wantCompaction := &protocol.CompactionStatus{Reason: "threshold", StartedMs: 1700000000000}
	if !reflect.DeepEqual(view.Compaction, wantCompaction) {
		t.Fatalf("Compaction = %+v, want %+v", view.Compaction, wantCompaction)
	}
	if !reflect.DeepEqual(view.Queue, []string{"second", "third"}) {
		t.Fatalf("Queue = %v, want [second third]", view.Queue)
	}
}
