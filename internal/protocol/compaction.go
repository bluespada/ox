package protocol

// CompactionPayload is the payload of compaction lifecycle events.
type CompactionPayload struct {
	Cycle        uint64 `json:"cycle,omitempty"`
	Reason       string `json:"reason,omitempty"`
	TokensBefore int    `json:"tokensBefore,omitempty"`
	TokensAfter  int    `json:"tokensAfter,omitempty"`
	Summary      string `json:"summary,omitempty"`
	DropRows     int    `json:"dropRows,omitempty"`
	Error        string `json:"error,omitempty"`
	Aborted      bool   `json:"aborted,omitempty"`
}

// CompactRequestPayload asks the app to compact the current session; Reason
// is "manual" or "threshold".
type CompactRequestPayload struct {
	Reason string `json:"reason,omitempty"`
}
