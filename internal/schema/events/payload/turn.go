package payload

import "encoding/json"

// TurnEvent is one ordered event published while a turn runs. Every turn
// event name carries this type: the name filters, Seq orders. The bus runs a
// separate handler goroutine per name, so a listener subscribed to several
// names reassembles order from Seq.
type TurnEvent struct {
	// Agent is the ID of the agent that produced the event.
	Agent     string          `json:"agent,omitempty"`
	Seq       uint64          `json:"seq"`
	Type      string          `json:"type"`
	Text      string          `json:"text,omitempty"`
	Name      string          `json:"name,omitempty"`
	Arguments json.RawMessage `json:"arguments,omitempty"`
	Result     string          `json:"result,omitempty"`
	Error      string          `json:"error,omitempty"`
	Canceled   bool            `json:"canceled,omitempty"`
	DurationMs int64           `json:"durationMs,omitempty"`
	Message   string          `json:"message,omitempty"`
}
