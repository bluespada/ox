package providers

import (
	"encoding/json"
	"net/http"
)

// WireAPI names a provider request format.
type WireAPI string

const (
	OpenAIResponses   WireAPI = "openai-responses"
	OpenAICompletions WireAPI = "openai-completions"
	AnthropicMessages WireAPI = "anthropic-messages"
)

type Role string

const (
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
	RoleTool      Role = "tool"
)

// Message is one transcript entry. Assistant fields replay prior output.
type Message struct {
	Role              Role
	Text              string
	Thinking          string
	ThinkingSignature string
	ThinkingRedacted  bool
	ToolCalls         []ToolCall
	ToolCallID        string
	ToolName          string
	IsError           bool
}

type ToolCall struct {
	ID             string
	Name           string
	Arguments      json.RawMessage
	ArgumentsError string
}

type Tool struct {
	Name        string
	Description string
	Parameters  json.RawMessage
}

type Model struct {
	ID        string
	Reasoning bool
	MaxOutput int
}

type Request struct {
	Model       Model
	System      string
	Messages    []Message
	Tools       []Tool
	Effort      string
	Temperature *float64
}

type Usage struct {
	Input      int
	Output     int
	CacheRead  int
	CacheWrite int
	Total      int
}

type StopReason string

const (
	StopReasonStop    StopReason = "stop"
	StopReasonLength  StopReason = "length"
	StopReasonToolUse StopReason = "toolUse"
	StopReasonError   StopReason = "error"
)

// AssistantMessage is the result of one stream.
type AssistantMessage struct {
	ID                string
	Model             string
	Text              string
	Thinking          string
	ThinkingSignature string
	ThinkingRedacted  bool
	ToolCalls         []ToolCall
	Usage             Usage
	StopReason        StopReason
	Error             string
}

type EventType string

const (
	EventTextDelta     EventType = "text_delta"
	EventThinkingDelta EventType = "thinking_delta"
	EventToolCall      EventType = "tool_call"
	EventDone          EventType = "done"
	EventError         EventType = "error"
)

type Event struct {
	Type     EventType
	Delta    string
	ToolCall *ToolCall
	Message  *AssistantMessage
	Error    string
}

// Stream yields events until a done or error event, then io.EOF.
type Stream interface {
	Next() (Event, error)
	Close() error
}

type ClientConfig struct {
	BaseURL    string
	APIKey     string
	Headers    map[string]string
	HTTPClient *http.Client
}
