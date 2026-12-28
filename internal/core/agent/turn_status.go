package agent

import (
	"time"

	"github.com/bluespada/ox/internal/protocol"
)

// nextTurnStatus advances the active-turn snapshot for one turn event. A turn
// start opens a fresh snapshot, a turn end clears it, and the events between
// update the status label and token totals the way a live screen derives them
// from the same events. A nil return means no turn is running.
func nextTurnStatus(current *protocol.TurnStatus, ev protocol.TurnEvent, now time.Time) *protocol.TurnStatus {
	switch ev.Topic {
	case protocol.TopicTurnStart:
		return &protocol.TurnStatus{Status: protocol.StatusWorking, StartedMs: now.UnixMilli()}
	case protocol.TopicTurnEnd, protocol.TopicTurnCanceled:
		return nil
	}
	if current == nil {
		return current
	}
	switch ev.Topic {
	case protocol.TopicReasoningDelta:
		if current.Status == protocol.StatusReasoning {
			return current
		}
		next := *current
		next.Status = protocol.StatusReasoning
		return &next
	case protocol.TopicToolCallStart:
		status := protocol.ToolStatus(ev.Name, ev.Arguments)
		if current.Status == status {
			return current
		}
		next := *current
		next.Status = status
		return &next
	case protocol.TopicUsage:
		usage := ev.Usage
		if ev.TurnUsage != nil {
			usage = ev.TurnUsage
		}
		if usage == nil || (current.Input == usage.Input && current.Output == usage.Output) {
			return current
		}
		next := *current
		next.Input = usage.Input
		next.Output = usage.Output
		return &next
	}
	return current
}
