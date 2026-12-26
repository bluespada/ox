package protocol

import "encoding/json"

// TurnPayload is the payload of turn and text events.
type TurnPayload struct {
	Seq        uint64 `json:"seq,omitempty"`
	Text       string `json:"text,omitempty"`
	Error      string `json:"error,omitempty"`
	DurationMs int64  `json:"durationMs,omitempty"`
}

// ToolPayload is the payload of tool call events.
type ToolPayload struct {
	Name       string          `json:"name,omitempty"`
	Arguments  json.RawMessage `json:"arguments,omitempty"`
	Result     string          `json:"result,omitempty"`
	Error      string          `json:"error,omitempty"`
	DurationMs int64           `json:"durationMs,omitempty"`
	Canceled   bool            `json:"canceled,omitempty"`
}

// ToolCancelPayload asks the runtime to cancel a running tool call.
type ToolCancelPayload struct {
	Name   string `json:"name,omitempty"`
	Reason string `json:"reason,omitempty"`
}

// QueuePayload is the payload of queue lifecycle events.
type QueuePayload struct {
	Text   string `json:"text,omitempty"`
	Mode   string `json:"mode,omitempty"`
	Reason string `json:"reason,omitempty"`
}
