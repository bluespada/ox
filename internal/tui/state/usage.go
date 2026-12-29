package state

import (
	"github.com/bluespada/ranch"

	"github.com/bluespada/ox/internal/protocol"
)

// Usage is the statusline's persisted session spend plus the active context
// size. It is one store because every producer (the attach snapshot and each
// TopicUsage event) publishes a complete UsageState, so consumers never mix
// two half-updated pieces.
var Usage = ranch.NewStore(protocol.UsageState{})

// SetUsage replaces the statusline usage snapshot wholesale.
func SetUsage(next protocol.UsageState) {
	Usage.Set(next)
}
