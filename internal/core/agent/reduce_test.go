package agent

import (
	"errors"
	"testing"

	"github.com/bluespada/ox/internal/protocol"
)

func newIdleState() State {
	return State{Queue: NewOrderedQueue(QueueOneAtATime, QueueOneAtATime, 0, 0, 0)}
}

func TestShouldStartTurnWhenSubmitArrivesWhileIdleAndAllowed(t *testing.T) {
	s := newIdleState()

	actions := Apply(&s, SubmitMsg{Prompt: "hello", Allowed: true})

	if s.Status != StatusBusy {
		t.Errorf("Status = %v, want StatusBusy", s.Status)
	}
	want := []Action{
		Emit{Name: protocol.TopicInputSubmit, Event: QueueEvent{Text: "hello", Mode: ModeSteer}},
		Notify{Kind: NotifySubmitted, Text: "hello"},
		StartTurn{Prompt: "hello"},
	}
	assertActions(t, actions, want)
}

func TestShouldQueueSteerWhenSubmitArrivesWhileBusy(t *testing.T) {
	s := newIdleState()
	s.Status = StatusBusy

	actions := Apply(&s, SubmitMsg{Prompt: "second", Allowed: true})

	want := []Action{
		Emit{Name: protocol.TopicInputSubmit, Event: QueueEvent{Text: "second", Mode: ModeSteer}},
		Notify{Kind: NotifyEnqueued, Text: "second", Mode: ModeSteer},
		Emit{Name: protocol.TopicQueueEnqueued, Event: QueueEvent{Text: "second", Mode: ModeSteer}},
	}
	assertActions(t, actions, want)
	if got := s.Queue.Len(); got != 1 {
		t.Errorf("queue len = %d, want 1", got)
	}
}

func TestShouldQueueSteerWhenGateRefusesIdleSubmit(t *testing.T) {
	s := newIdleState()

	actions := Apply(&s, SubmitMsg{Prompt: "hello", Allowed: false})

	if s.Status != StatusIdle {
		t.Errorf("Status = %v, want StatusIdle", s.Status)
	}
	for _, action := range actions {
		if _, ok := action.(StartTurn); ok {
			t.Fatal("actions include StartTurn, want none when the gate refused")
		}
	}
	if got := s.Queue.Len(); got != 1 {
		t.Errorf("queue len = %d, want the prompt queued", got)
	}
}

func TestShouldDropQueuedMessageWhenQueueIsFull(t *testing.T) {
	s := State{Queue: NewOrderedQueue(QueueOneAtATime, QueueOneAtATime, 1, 0, 0)}
	s.Status = StatusBusy
	_ = s.Queue.Enqueue("first", ModeSteer)

	actions := Apply(&s, EnqueueMsg{Text: "second", Mode: ModeSteer})

	want := []Action{
		Notify{Kind: NotifyNoted, Text: "queue is full"},
		Emit{Name: protocol.TopicQueueDropped, Event: QueueEvent{Text: "second", Mode: ModeSteer, Reason: "queue is full"}},
	}
	assertActions(t, actions, want)
	if got := s.Queue.Len(); got != 1 {
		t.Errorf("queue len = %d, want 1 after the rejection", got)
	}
}

func TestShouldDropQueuedMessageWhenOversize(t *testing.T) {
	s := State{Queue: NewOrderedQueue(QueueOneAtATime, QueueOneAtATime, 4, 2, 0)}
	s.Status = StatusBusy

	actions := Apply(&s, EnqueueMsg{Text: "too long", Mode: ModeSteer})

	want := []Action{
		Notify{Kind: NotifyNoted, Text: "message is too large to queue"},
		Emit{Name: protocol.TopicQueueDropped, Event: QueueEvent{Text: "too long", Mode: ModeSteer, Reason: "message is too large to queue"}},
	}
	assertActions(t, actions, want)
	if got := s.Queue.Len(); got != 0 {
		t.Errorf("queue len = %d, want 0 after the rejection", got)
	}
}

func TestShouldFlushQueueToDraftWhenCancelArrives(t *testing.T) {
	s := newIdleState()
	s.Status = StatusBusy
	_ = s.Queue.Enqueue("second", ModeSteer)
	_ = s.Queue.Enqueue("third", ModeFollowUp)

	actions := Apply(&s, CancelMsg{})

	want := []Action{
		StopTurn{},
		DraftAppend{Text: "second\nthird"},
		Notify{Kind: NotifyQueueCleared},
		Emit{Name: protocol.TopicQueueCleared},
	}
	assertActions(t, actions, want)
	if got := s.Queue.Len(); got != 0 {
		t.Errorf("queue len = %d, want 0 after cancel", got)
	}
}

func TestShouldCancelWithNoDraftWhenQueueEmpty(t *testing.T) {
	s := newIdleState()
	s.Status = StatusBusy

	actions := Apply(&s, CancelMsg{})

	assertActions(t, actions, []Action{StopTurn{}})
}

func TestShouldReturnQueueToDraftWhenTurnFails(t *testing.T) {
	s := newIdleState()
	s.Status = StatusBusy
	_ = s.Queue.Enqueue("left over", ModeSteer)

	actions := Apply(&s, TurnEndMsg{Err: errors.New("boom")})

	want := []Action{
		DraftAppend{Text: "left over"},
		Notify{Kind: NotifyQueueCleared},
		Emit{Name: protocol.TopicQueueCleared},
	}
	assertActions(t, actions, want)
	if s.Status != StatusIdle {
		t.Errorf("Status = %v, want StatusIdle", s.Status)
	}
}

func TestShouldGoIdleWhenCleanTurnEndsWithEmptyQueue(t *testing.T) {
	s := newIdleState()
	s.Status = StatusBusy

	actions := Apply(&s, TurnEndMsg{})

	if len(actions) != 0 {
		t.Errorf("actions = %+v, want none", actions)
	}
	if s.Status != StatusIdle {
		t.Errorf("Status = %v, want StatusIdle", s.Status)
	}
}

func TestShouldStartNextTurnInEnqueueOrderWhenCleanTurnEnds(t *testing.T) {
	s := newIdleState()
	s.Status = StatusBusy
	_ = s.Queue.Enqueue("a", ModeFollowUp)
	_ = s.Queue.Enqueue("b", ModeSteer)

	actions := Apply(&s, TurnEndMsg{})

	want := []Action{
		Notify{Kind: NotifyDelivered, Text: "a"},
		Emit{Name: protocol.TopicQueueDelivered, Event: QueueEvent{Text: "a", Mode: ModeFollowUp}},
		StartTurn{Prompt: "a"},
	}
	assertActions(t, actions, want)
	if s.Status != StatusBusy {
		t.Errorf("Status = %v, want StatusBusy while the next turn starts", s.Status)
	}
	if got := s.Queue.Len(); got != 1 {
		t.Errorf("queue len = %d, want 1 remaining", got)
	}
}

func TestShouldRecordEntryWhenStepDoneArrives(t *testing.T) {
	s := newIdleState()
	entry := Entry{Role: "assistant", Text: "hi"}

	actions := Apply(&s, StepDoneMsg{Entry: entry})

	if len(actions) != 0 {
		t.Errorf("actions = %+v, want none", actions)
	}
	if len(s.Entries) != 1 || s.Entries[0] != entry {
		t.Errorf("Entries = %+v, want the single step entry", s.Entries)
	}
}

func TestShouldIgnoreZeroEntryWhenStepDoneArrives(t *testing.T) {
	s := newIdleState()

	Apply(&s, StepDoneMsg{})

	if len(s.Entries) != 0 {
		t.Errorf("Entries = %+v, want empty for a zero entry", s.Entries)
	}
}

func TestShouldForgetOrderedEntryWhenDeliveredArrives(t *testing.T) {
	s := newIdleState()
	s.Status = StatusBusy
	_ = s.Queue.Enqueue("a", ModeSteer)
	_ = s.Queue.Enqueue("b", ModeSteer)
	_ = s.Queue.Steering().Drain()

	actions := Apply(&s, DeliveredMsg{Mode: ModeSteer, Text: "a"})

	want := []Action{
		Notify{Kind: NotifyDelivered, Text: "a"},
		Emit{Name: protocol.TopicQueueDelivered, Event: QueueEvent{Text: "a", Mode: ModeSteer}},
	}
	assertActions(t, actions, want)
	if got := s.Queue.Len(); got != 1 {
		t.Errorf("queue len = %d, want 1 after delivery", got)
	}
}

func TestShouldRecordUsageAndReportWhenUsageArrives(t *testing.T) {
	s := newIdleState()
	usage := &protocol.Usage{Input: 10, Output: 5, TotalTokens: 15}

	actions := Apply(&s, UsageMsg{Usage: usage, ContextWindow: 1000})

	if s.Usage.Input != 10 || s.Usage.Output != 5 || s.ContextUsed != 1000 {
		t.Errorf("usage = %+v context = %d, want 10/5/1000", s.Usage, s.ContextUsed)
	}
	if s.TurnUsage.Input != 10 || s.TurnUsage.Output != 5 {
		t.Errorf("turn usage = %+v, want cumulative 10/5", s.TurnUsage)
	}
	assertActions(t, actions, []Action{ObserveUsage{Usage: usage, ContextWindow: 1000}})
}

func TestShouldMarkCompactionRunningWhenCompactionStarts(t *testing.T) {
	s := newIdleState()

	actions := Apply(&s, CompactionStartMsg{Reason: ReasonManual})

	if len(actions) != 0 {
		t.Errorf("actions = %+v, want none", actions)
	}
	if !s.Compaction.Running {
		t.Error("Compaction.Running = false, want true while a compaction runs")
	}
}

func TestShouldClearRunningAndWatermarkWhenCompactionSucceeds(t *testing.T) {
	s := newIdleState()
	s.Compaction = CompactionState{Running: true, FailedAt: 500}

	Apply(&s, CompactionResultMsg{Reason: ReasonThreshold})

	if s.Compaction.Running || s.Compaction.FailedAt != 0 || s.Compaction.Cycles != 1 {
		t.Errorf("Compaction = %+v, want not running, watermark cleared, one cycle", s.Compaction)
	}
}

func TestShouldRecordWatermarkWhenThresholdCompactionFails(t *testing.T) {
	s := newIdleState()
	s.Compaction = CompactionState{Running: true}

	Apply(&s, CompactionFailedMsg{Reason: ReasonThreshold, Tokens: 500})

	if s.Compaction.Running || s.Compaction.FailedAt != 500 {
		t.Errorf("Compaction = %+v, want not running and watermark 500", s.Compaction)
	}
}

func TestShouldKeepWatermarkWhenManualCompactionFails(t *testing.T) {
	s := newIdleState()
	s.Compaction = CompactionState{Running: true, FailedAt: 500}

	Apply(&s, CompactionFailedMsg{Reason: ReasonManual, Tokens: 900})

	if s.Compaction.FailedAt != 500 {
		t.Errorf("Compaction.FailedAt = %d, want the earlier 500 (a manual run does not set the watermark)", s.Compaction.FailedAt)
	}
}

func TestShouldRecordModelWhenSetModelArrives(t *testing.T) {
	s := newIdleState()

	Apply(&s, SetModelMsg{Ref: "acme/fast"})

	if s.Model != "acme/fast" {
		t.Errorf("Model = %q, want acme/fast", s.Model)
	}
}

func TestShouldRecordEffortWhenSetEffortArrives(t *testing.T) {
	s := newIdleState()

	Apply(&s, SetEffortMsg{Level: "high"})

	if s.Effort != "high" {
		t.Errorf("Effort = %q, want high", s.Effort)
	}
}

func TestShouldRecordSessionWhenResumeArrives(t *testing.T) {
	s := newIdleState()

	Apply(&s, ResumeMsg{SessionID: "s1"})

	if s.SessionID != "s1" {
		t.Errorf("SessionID = %q, want s1", s.SessionID)
	}
}

func TestShouldClearSessionAndEntriesWhenNewSessionArrives(t *testing.T) {
	s := newIdleState()
	s.SessionID = "s1"
	s.Entries = []Entry{{Text: "old"}}

	Apply(&s, NewSessionMsg{})

	if s.SessionID != "" || len(s.Entries) != 0 {
		t.Errorf("state after new session = %q/%d, want empty/0", s.SessionID, len(s.Entries))
	}
}

func TestShouldAnswerCallerWhenFlushArrives(t *testing.T) {
	s := newIdleState()
	s.Status = StatusBusy
	_ = s.Queue.Enqueue("a", ModeSteer)
	_ = s.Queue.Enqueue("b", ModeFollowUp)
	reply := make(chan flushedQueue, 1)

	actions := Apply(&s, FlushMsg{Reply: reply})

	got := <-reply
	if !got.OK || got.Text != "a\nb" {
		t.Errorf("flushed = %+v, want a\nb/true", got)
	}
	if s.Queue.Len() != 0 {
		t.Errorf("queue len = %d, want 0 after flush", s.Queue.Len())
	}
	want := []Action{
		Notify{Kind: NotifyQueueCleared},
		Emit{Name: protocol.TopicQueueCleared},
	}
	assertActions(t, actions, want)
}

func TestShouldIgnoreUnknownMessageWhenApply(t *testing.T) {
	s := newIdleState()

	actions := Apply(&s, nil)

	if len(actions) != 0 {
		t.Errorf("actions = %+v, want none", actions)
	}
}

func assertActions(t *testing.T, got, want []Action) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("actions = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("action %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}
