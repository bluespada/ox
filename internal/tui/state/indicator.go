package state

import (
	"github.com/bluespada/ranch"

	"github.com/bluespada/ox/internal/protocol"
)

// Turn status labels the indicator shows while a turn runs. A tool call
// replaces the status with its own reported status.
const (
	StatusWorking   = protocol.StatusWorking
	StatusReasoning = protocol.StatusReasoning
)

// IndicatorState is the live turn indicator state in the TUI's global state:
// whether a turn is active, the phase status beside the spinner, the latest
// provider response's token counts, the unix millisecond the turn started, and
// the elapsed time the ticker updates.
type IndicatorState struct {
	Active    bool
	Status    string
	Input     int
	Output    int
	StartedMs int64
	ElapsedMs int64
}

// Indicator is the package-level store the indicator component consumes.
// Components read it through ranch.Use selectors so an elapsed or status
// change redraws only the indicator scope, not the whole screen.
var Indicator = ranch.NewStore(IndicatorState{})
