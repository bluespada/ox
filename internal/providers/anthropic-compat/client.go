package anthropiccompat

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/option"

	"github.com/bluespada/ox/internal/protocol"
)

const (
	anthropicVersion  = "2023-06-01"
	noToolOutput      = "(no tool output)"
	defaultMaxTokens  = 16384
	minAnswerTokens   = 1024
	redactedReasoning = "[Reasoning redacted]"
)

type Client struct {
	baseURL string
	apiKey  string
	headers map[string]string
	sdk     anthropic.Client
}

func New(cfg protocol.ClientConfig) *Client {
	c := &Client{
		baseURL: strings.TrimRight(cfg.BaseURL, "/"),
		apiKey:  cfg.APIKey,
		headers: cfg.Headers,
	}
	opts := []option.RequestOption{
		option.WithoutEnvironmentDefaults(),
		option.WithMaxRetries(0),
		option.WithHeader("anthropic-version", anthropicVersion),
	}
	if base := sdkBaseURL(cfg.BaseURL); base != "" {
		opts = append(opts, option.WithBaseURL(base))
	}
	if cfg.HTTPClient != nil {
		opts = append(opts, option.WithHTTPClient(cfg.HTTPClient))
	}
	if c.apiKey != "" {
		opts = append(opts, option.WithAPIKey(c.apiKey))
	}
	if !hasHeader(c.headers, "User-Agent") {
		opts = append(opts, option.WithHeader("User-Agent", protocol.UserAgent))
	}
	for name, value := range c.headers {
		opts = append(opts, option.WithHeader(name, value))
	}
	c.sdk = anthropic.NewClient(opts...)
	return c
}

func sdkBaseURL(baseURL string) string {
	return strings.TrimSuffix(strings.TrimRight(baseURL, "/"), "/v1")
}

func (c *Client) validate() error {
	if c.baseURL == "" {
		return protocol.ErrMissingBaseURL
	}
	if c.apiKey == "" && !hasHeader(c.headers, "x-api-key") && !hasHeader(c.headers, "authorization") {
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

func mapAnthropicError(err error) error {
	if err == nil {
		return nil
	}
	var apiErr *anthropic.Error
	if errors.As(err, &apiErr) && apiErr.StatusCode >= 400 {
		return &protocol.APIError{StatusCode: apiErr.StatusCode, Body: anthropicErrorBody(apiErr)}
	}
	return err
}

func anthropicEventError(err error) (string, bool) {
	var apiErr *anthropic.Error
	if !errors.As(err, &apiErr) || apiErr.StatusCode >= 400 {
		return "", false
	}
	var payload struct {
		Error struct {
			Type    string `json:"type"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal([]byte(apiErr.RawJSON()), &payload) == nil {
		if payload.Error.Message != "" {
			return payload.Error.Message, true
		}
		if payload.Error.Type != "" {
			return payload.Error.Type, true
		}
	}
	if eventType := string(apiErr.Type()); eventType != "" {
		return eventType, true
	}
	return apiErr.Error(), true
}

func anthropicErrorBody(apiErr *anthropic.Error) string {
	if apiErr.Response != nil && apiErr.Response.Body != nil {
		if data, err := io.ReadAll(apiErr.Response.Body); err == nil {
			if body := strings.TrimSpace(string(data)); body != "" {
				return body
			}
		}
	}
	return strings.TrimSpace(apiErr.RawJSON())
}
