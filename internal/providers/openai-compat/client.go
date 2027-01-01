package openaicompat

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"

	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/option"

	"github.com/bluespada/ox/internal/protocol"
)

const noToolOutput = "(no tool output)"

type Client struct {
	baseURL string
	apiKey  string
	headers map[string]string
	sdk     openai.Client
}

func New(cfg protocol.ClientConfig) *Client {
	c := &Client{
		baseURL: strings.TrimRight(cfg.BaseURL, "/"),
		apiKey:  cfg.APIKey,
		headers: cfg.Headers,
	}
	opts := []option.RequestOption{
		option.WithMaxRetries(0),
		option.WithHeaderDel("OpenAI-Organization"),
		option.WithHeaderDel("OpenAI-Project"),
	}
	if c.baseURL != "" {
		opts = append(opts, option.WithBaseURL(c.baseURL))
	}
	if c.apiKey != "" {
		opts = append(opts, option.WithAPIKey(c.apiKey))
	}
	if !hasHeader(c.headers, "User-Agent") {
		opts = append(opts, option.WithHeader("User-Agent", protocol.UserAgent))
	}
	if cfg.HTTPClient != nil {
		opts = append(opts, option.WithHTTPClient(cfg.HTTPClient))
	}
	for name, value := range c.headers {
		opts = append(opts, option.WithHeader(name, value))
	}
	c.sdk = openai.NewClient(opts...)
	return c
}

func (c *Client) validate() error {
	if c.baseURL == "" {
		return protocol.ErrMissingBaseURL
	}
	if c.apiKey == "" && !hasHeader(c.headers, "authorization") && !hasHeader(c.headers, "cf-aig-authorization") {
		return protocol.ErrMissingAPIKey
	}
	return nil
}

func hasHeader(headers map[string]string, name string) bool {
	for key, value := range headers {
		if strings.EqualFold(key, name) && strings.TrimSpace(value) != "" {
			return true
		}
	}
	return false
}

func rawObject(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 || !json.Valid(raw) {
		return json.RawMessage(`{}`)
	}
	return raw
}

func parametersMap(raw json.RawMessage) map[string]any {
	params := map[string]any{}
	if len(raw) == 0 {
		return params
	}
	if err := json.Unmarshal(raw, &params); err != nil {
		return map[string]any{}
	}
	return params
}

func toolArguments(raw []byte) (args json.RawMessage, errText string) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return json.RawMessage(`{}`), ""
	}
	if !json.Valid(trimmed) {
		return json.RawMessage(`{}`), "invalid tool call arguments: " + string(trimmed)
	}
	return json.RawMessage(trimmed), ""
}

func reasoningEnabled(effort string) (bool, error) {
	return protocol.EffortEnabled(effort)
}

func errorMessage(code, message string) string {
	switch {
	case code != "" && message != "":
		return code + ": " + message
	case message != "":
		return message
	case code != "":
		return code
	default:
		return "unknown provider error"
	}
}

func mapOpenAIError(err error) error {
	if err == nil {
		return nil
	}
	var apiErr *openai.Error
	if errors.As(err, &apiErr) {
		return &protocol.APIError{StatusCode: apiErr.StatusCode, Body: openAIErrorBody(apiErr)}
	}
	return err
}

func openAIErrorBody(apiErr *openai.Error) string {
	if apiErr.Response != nil && apiErr.Response.Body != nil {
		if data, err := io.ReadAll(apiErr.Response.Body); err == nil {
			if body := strings.TrimSpace(string(data)); body != "" {
				return body
			}
		}
	}
	if raw := strings.TrimSpace(apiErr.RawJSON()); raw != "" {
		return raw
	}
	return apiErr.Message
}
