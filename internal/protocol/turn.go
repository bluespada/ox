package protocol

import (
	"encoding/json"
	"strings"
)

// Turn status labels the indicator shows while a turn runs. A tool call
// replaces the status with its own reported status.
const (
	StatusWorking   = "working"
	StatusReasoning = "reasoning"
)

// ToolStatus returns the status text a tool call reports. codemode carries a
// short status argument in its JSON arguments; any other tool falls back to
// its name, and an anonymous call keeps the working label.
func ToolStatus(name string, arguments json.RawMessage) string {
	if len(arguments) > 0 {
		var args struct {
			Status string `json:"status"`
		}
		if err := json.Unmarshal(arguments, &args); err == nil {
			if status := strings.TrimSpace(args.Status); status != "" {
				return status
			}
		}
	}
	if name != "" {
		return name
	}
	return StatusWorking
}

// TurnEvent is one ordered event published while a turn runs. Topic names
// the event kind and Seq orders the turn's events.
type TurnEvent struct {
	// Session is the session ID of the agent that produced the event.
	Session    string          `json:"session,omitempty"`
	Seq        uint64          `json:"seq"`
	Topic      Topic           `json:"topic"`
	Text       string          `json:"text,omitempty"`
	Name       string          `json:"name,omitempty"`
	Arguments  json.RawMessage `json:"arguments,omitempty"`
	Result     string          `json:"result,omitempty"`
	Error      string          `json:"error,omitempty"`
	Canceled   bool            `json:"canceled,omitempty"`
	DurationMs int64           `json:"durationMs,omitempty"`
	Message    string          `json:"message,omitempty"`
	// UsageState is the unified usage snapshot sent with TopicUsage: the
	// session totals, the running turn's usage, and the active context size.
	UsageState *UsageState `json:"usageState,omitempty"`
	// Queue is the queued prompt snapshot sent with TopicQueueState: every
	// prompt waiting behind the running turn, oldest first.
	Queue *QueuePayload `json:"queue,omitempty"`
	// MCP is the server snapshot sent with TopicMCPState: every configured
	// server, whole, so a client replaces its list instead of merging deltas.
	MCP []MCPServerSummary `json:"mcp,omitempty"`
}

// TaskSignalPayload is the payload delivered to a task memo.
type TaskSignalPayload struct {
	Name    string          `json:"name"`
	Version int             `json:"version"`
	Key     string          `json:"key"`
	Value   json.RawMessage `json:"value"`
}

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

// QueuePayload is the payload of queue lifecycle events. Items is the whole
// queued prompt list on a QueueState event, oldest first.
type QueuePayload struct {
	Items  []string `json:"items,omitempty"`
	Text   string   `json:"text,omitempty"`
	Mode   string   `json:"mode,omitempty"`
	Reason string   `json:"reason,omitempty"`
}
