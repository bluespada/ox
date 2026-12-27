package protocol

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

// ReasoningBlock is one ordered thinking block from a provider reply. Text
// and Signature hold a signed thinking block; Redacted blocks carry Data.
type ReasoningBlock struct {
	Redacted  bool   `json:"redacted,omitempty"`
	Text      string `json:"text,omitempty"`
	Signature string `json:"signature,omitempty"`
	Data      string `json:"data,omitempty"`
}

// Image is one image attached to a message. URL holds a remote URL or a data
// URL; otherwise Data holds base64 bytes with MediaType.
type Image struct {
	URL       string `json:"url,omitempty"`
	Data      string `json:"data,omitempty"`
	MediaType string `json:"mediaType,omitempty"`
}

// SourceURL returns the image as a URL a provider can fetch: URL when set,
// otherwise a data URL built from MediaType and Data (image/png when MediaType
// is empty). It returns "" when the image carries neither.
func (i Image) SourceURL() string {
	if i.URL != "" {
		return i.URL
	}
	if i.Data == "" {
		return ""
	}
	mediaType := i.MediaType
	if mediaType == "" {
		mediaType = "image/png"
	}
	return "data:" + mediaType + ";base64," + i.Data
}

// Message is one transcript entry. Assistant fields replay prior output.
type Message struct {
	Role               Role             `json:"role"`
	Text               string           `json:"text,omitempty"`
	Images             []Image          `json:"images,omitempty"`
	Reasoning          string           `json:"reasoning,omitempty"`
	ReasoningSignature string           `json:"reasoningSignature,omitempty"`
	ReasoningRedacted  bool             `json:"reasoningRedacted,omitempty"`
	ReasoningBlocks    []ReasoningBlock `json:"reasoningBlocks,omitempty"`
	ToolCalls          []ToolCall       `json:"toolCalls,omitempty"`
	ToolCallID         string           `json:"toolCallId,omitempty"`
	ToolName           string           `json:"toolName,omitempty"`
	IsError            bool             `json:"isError,omitempty"`
}

type ToolCall struct {
	ID             string          `json:"id"`
	Name           string          `json:"name"`
	Arguments      json.RawMessage `json:"arguments,omitempty"`
	ArgumentsError string          `json:"argumentsError,omitempty"`
}

type ToolDefinition struct {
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
	Tools       []ToolDefinition
	Effort      string
	Temperature *float64
}

type Usage struct {
	Input        int   `json:"input"`
	Output       int   `json:"output"`
	CacheRead    int   `json:"cacheRead"`
	CacheWrite   int   `json:"cacheWrite"`
	CacheWrite1h *int  `json:"cacheWrite1h,omitempty"`
	Reasoning    *int  `json:"reasoning,omitempty"`
	TotalTokens  int   `json:"totalTokens"`
	Cost         *Cost `json:"cost,omitempty"`
}

// Cost is the USD price of one response. A nil Usage.Cost means the price is
// unknown, which is distinct from a zero cost.
type Cost struct {
	Input        float64 `json:"input"`
	Output       float64 `json:"output"`
	CacheRead    float64 `json:"cacheRead"`
	CacheWrite   float64 `json:"cacheWrite"`
	Total        float64 `json:"total"`
	FromProvider bool    `json:"fromProvider,omitempty"`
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
	ReasoningBlocks    []ReasoningBlock
	ToolCalls          []ToolCall
	Usage              Usage
	StopReason         StopReason
	Error              string
}

// StreamEvent is one provider stream chunk: a text delta, a tool call, a
// done or error signal.
type StreamEvent struct {
	Type       string
	Delta      string
	ToolCall   *ToolCall
	Result     string
	Message    *AssistantMessage
	Error      string
	DurationMs int64
	// Usage carries the running token usage a provider reports mid-stream,
	// set on EventUsage events so the UI can show tokens before the step ends.
	Usage *Usage
}

// Event is the stream chunk alias kept for providers that named the stream
// event type before it moved here.
type Event = StreamEvent

// Stream yields events until a done or error event, then io.EOF.
type Stream interface {
	Next() (StreamEvent, error)
	Close() error
}

// ImageRequest asks a provider to generate images from a prompt.
type ImageRequest struct {
	Model  string
	Prompt string
	Size   string
	N      int
}

// GeneratedImage is one image returned by generation: base64 Data with
// MediaType, or a remote URL.
type GeneratedImage struct {
	Data          string
	MediaType     string
	URL           string
	RevisedPrompt string
}

// ImageResponse is the result of one generation request.
type ImageResponse struct {
	Images []GeneratedImage
}

type ClientConfig struct {
	BaseURL    string
	APIKey     string
	Headers    map[string]string
	HTTPClient *http.Client
}
