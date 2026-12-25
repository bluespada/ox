package app

import (
	"github.com/bluespada/ox/internal/core/bus"
	"github.com/bluespada/ox/internal/schema/events"
	"github.com/bluespada/ox/internal/schema/events/payload"
)

// turnTopics are the event names the screen subscribes to for turn events.
var turnTopics = []string{
	events.EventReasoningDelta,
	events.EventTextDelta,
	events.EventToolCallStart,
	events.EventToolCallEnd,
	events.EventToolCallCanceled,
	events.EventTurnEnd,
	events.EventTurnCanceled,
	events.EventDone,
	events.EventError,
}

// compactionTopics are the session compaction lifecycle event names.
var compactionTopics = []string{
	events.EventSessionCompactStart,
	events.EventSessionCompactErr,
	events.EventSessionCompactResult,
	events.EventSessionCompact,
}

// localListener is the bus-backed Listener. It is the only place that maps an
// emitted event to its bus payload type.
type localListener struct {
	bus *bus.Bus
}

// Deliver publishes ev on the bus: a payload type the bus understands is
// emitted under its own name; anything else has no local mapping and is
// dropped with the caller none the wiser.
func (l localListener) Deliver(_, name string, ev any) {
	if l.bus == nil {
		return
	}
	switch typed := ev.(type) {
	case payload.TurnEvent:
		_ = l.bus.Emit(typed.Type, typed)
	case payload.CompactionPayload:
		_ = l.bus.Emit(typed.Type, typed)
	case payload.QueuePayload:
		_ = l.bus.Emit(name, typed)
	}
}
