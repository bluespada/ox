package transport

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
	Role               Role       `json:"role"`
	Text               string     `json:"text,omitempty"`
	Reasoning          string     `json:"reasoning,omitempty"`
	ReasoningSignature string     `json:"reasoningSignature,omitempty"`
	ReasoningRedacted  bool       `json:"reasoningRedacted,omitempty"`
	ToolCalls          []ToolCall `json:"toolCalls,omitempty"`
	ToolCallID         string     `json:"toolCallId,omitempty"`
	ToolName           string     `json:"toolName,omitempty"`
	IsError            bool       `json:"isError,omitempty"`
}

type ToolCall struct {
	ID             string          `json:"id"`
	Name           string          `json:"name"`
	Arguments      json.RawMessage `json:"arguments,omitempty"`
	ArgumentsError string          `json:"argumentsError,omitempty"`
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
	Input        int  `json:"input"`
	Output       int  `json:"output"`
	CacheRead    int  `json:"cacheRead"`
	CacheWrite   int  `json:"cacheWrite"`
	CacheWrite1h *int `json:"cacheWrite1h,omitempty"`
	Reasoning    *int `json:"reasoning,omitempty"`
	TotalTokens  int  `json:"totalTokens"`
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
	ID                 string
	Model              string
	Text               string
	Reasoning          string
	ReasoningSignature string
	ReasoningRedacted  bool
	ToolCalls          []ToolCall
	Usage              Usage
	StopReason         StopReason
	Error              string
}

type Event struct {
	Type     string
	Delta    string
	ToolCall *ToolCall
	Result   string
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
