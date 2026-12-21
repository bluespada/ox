package payload

import "encoding/json"

// ToolCallPayload describes one opcode tool call lifecycle event.
type ToolCallPayload struct {
	Name       string          `json:"name"`
	Arguments  json.RawMessage `json:"arguments,omitempty"`
	Result     string          `json:"result,omitempty"`
	Error      string          `json:"error,omitempty"`
	DurationMs int64           `json:"durationMs,omitempty"`
	Canceled   bool            `json:"canceled,omitempty"`
}

// ToolCancelPayload asks the runtime to cancel a running tool call. An empty
// Name cancels the current call regardless of tool.
type ToolCancelPayload struct {
	Name   string `json:"name,omitempty"`
	Reason string `json:"reason,omitempty"`
}
