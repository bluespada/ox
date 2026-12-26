package payload

import "github.com/bluespada/ox/internal/schema/transport"

// Compaction reasons carried by CompactionPayload.
const (
	ReasonManual    = "manual"
	ReasonThreshold = "threshold"
)

// CompactionPayload describes one session compaction lifecycle event. Start
// carries the reason and the tokens before; Result carries the summary and
// both token counts; Err carries Error; End closes the cycle.
type CompactionPayload struct {
	// Agent is the ID of the agent that ran the compaction.
	Agent string `json:"agent,omitempty"`
	// Cycle identifies one compaction; Seq orders its events within it. The
	// bus runs a handler goroutine per event name, so a listener subscribed to
	// several names reassembles order from Cycle and Seq.
	Cycle        uint64 `json:"cycle,omitempty"`
	Seq          uint64 `json:"seq,omitempty"`
	Type         string `json:"type,omitempty"`
	Reason       string `json:"reason,omitempty"`
	TokensBefore int    `json:"tokensBefore,omitempty"`
	TokensAfter  int    `json:"tokensAfter,omitempty"`
	Summary      string `json:"summary,omitempty"`
	// DropRows is how many leading transcript rows the compaction superseded,
	// so the screen drops them and draws the kept tail under a notice, with
	// the summary row after it.
	DropRows int              `json:"dropRows,omitempty"`
	Error    string           `json:"error,omitempty"`
	Usage    *transport.Usage `json:"usage,omitempty"`
	Aborted  bool             `json:"aborted,omitempty"`
}
