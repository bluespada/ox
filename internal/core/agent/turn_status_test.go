package agent

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/bluespada/ox/internal/protocol"
)

func statusTestNow() time.Time {
	return time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
}

func TestShouldOpenWorkingTurnStatusWhenTurnStarts(t *testing.T) {
	now := statusTestNow()

	got := nextTurnStatus(nil, &protocol.TurnEvent{Topic: protocol.TopicTurnStart}, now)

	if got == nil || got.Status != protocol.StatusWorking || got.StartedMs != now.UnixMilli() || got.Input != 0 || got.Output != 0 {
		t.Fatalf("turn status = %+v, want working started at %d with zero usage", got, now.UnixMilli())
	}
}

func TestShouldResetTurnStatusWhenAnotherTurnStarts(t *testing.T) {
	now := statusTestNow()
	previous := &protocol.TurnStatus{Status: protocol.StatusReasoning, Input: 100, Output: 50, StartedMs: 111}

	got := nextTurnStatus(previous, &protocol.TurnEvent{Topic: protocol.TopicTurnStart}, now)

	if got == nil || got.Status != protocol.StatusWorking || got.StartedMs != now.UnixMilli() || got.Input != 0 || got.Output != 0 {
		t.Fatalf("turn status = %+v, want fresh working status", got)
	}
}

func TestShouldMarkTurnStatusReasoningWhenReasoningDeltaArrives(t *testing.T) {
	current := &protocol.TurnStatus{Status: protocol.StatusWorking, Input: 10, Output: 5, StartedMs: 111}

	got := nextTurnStatus(current, &protocol.TurnEvent{Topic: protocol.TopicReasoningDelta, Text: "think"}, statusTestNow())

	if got == nil || got.Status != protocol.StatusReasoning || got.StartedMs != 111 || got.Input != 10 || got.Output != 5 {
		t.Fatalf("turn status = %+v, want reasoning preserving started and usage", got)
	}
}

func TestShouldMarkTurnStatusWithToolStatusWhenToolCallStarts(t *testing.T) {
	current := &protocol.TurnStatus{Status: protocol.StatusWorking, StartedMs: 111}

	got := nextTurnStatus(current, &protocol.TurnEvent{
		Topic:     protocol.TopicToolCallStart,
		Name:      "codemode",
		Arguments: json.RawMessage(`{"code":"1","status":"reading files"}`),
	}, statusTestNow())

	if got == nil || got.Status != "reading files" {
		t.Fatalf("turn status = %+v, want reading files", got)
	}
}

func TestShouldKeepTurnStatusWhenTextDeltaArrives(t *testing.T) {
	current := &protocol.TurnStatus{Status: "reading files", StartedMs: 111}

	got := nextTurnStatus(current, &protocol.TurnEvent{Topic: protocol.TopicTextDelta, Text: "hi"}, statusTestNow())

	if got == nil || got.Status != "reading files" || got.StartedMs != 111 {
		t.Fatalf("turn status = %+v, want reading files kept", got)
	}
}

func TestShouldUseTurnUsageWhenUsageEventCarriesTurnTotal(t *testing.T) {
	current := &protocol.TurnStatus{Status: protocol.StatusWorking, StartedMs: 111}

	got := nextTurnStatus(current, &protocol.TurnEvent{
		Topic:     protocol.TopicUsage,
		Usage:     &protocol.Usage{Input: 10, Output: 2},
		TurnUsage: &protocol.Usage{Input: 12, Output: 3},
	}, statusTestNow())

	if got == nil || got.Input != 12 || got.Output != 3 {
		t.Fatalf("turn status = %+v, want turn total 12/3", got)
	}
}

func TestShouldUseStepUsageWhenUsageEventHasNoTurnTotal(t *testing.T) {
	current := &protocol.TurnStatus{Status: protocol.StatusWorking, StartedMs: 111}

	got := nextTurnStatus(current, &protocol.TurnEvent{
		Topic: protocol.TopicUsage,
		Usage: &protocol.Usage{Input: 10, Output: 2},
	}, statusTestNow())

	if got == nil || got.Input != 10 || got.Output != 2 {
		t.Fatalf("turn status = %+v, want step usage 10/2", got)
	}
}

func TestShouldClearTurnStatusWhenTurnEnds(t *testing.T) {
	current := &protocol.TurnStatus{Status: protocol.StatusWorking, StartedMs: 111}

	got := nextTurnStatus(current, &protocol.TurnEvent{Topic: protocol.TopicTurnEnd}, statusTestNow())

	if got != nil {
		t.Fatalf("turn status = %+v, want nil after turn end", got)
	}
}

func TestShouldClearTurnStatusWhenTurnCanceled(t *testing.T) {
	current := &protocol.TurnStatus{Status: protocol.StatusWorking, StartedMs: 111}

	got := nextTurnStatus(current, &protocol.TurnEvent{Topic: protocol.TopicTurnCanceled}, statusTestNow())

	if got != nil {
		t.Fatalf("turn status = %+v, want nil after turn canceled", got)
	}
}

func TestShouldIgnoreTurnEventsWhenNoTurnIsActive(t *testing.T) {
	got := nextTurnStatus(nil, &protocol.TurnEvent{Topic: protocol.TopicReasoningDelta, Text: "think"}, statusTestNow())

	if got != nil {
		t.Fatalf("turn status = %+v, want nil while idle", got)
	}
}
