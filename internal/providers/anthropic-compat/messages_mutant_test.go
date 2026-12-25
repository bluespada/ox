package anthropiccompat

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"github.com/bluespada/ox/internal/schema/transport"
)

func TestShouldTrimTrailingSlashBeforeStrippingV1WhenBuildingSDKBaseURL(t *testing.T) {
	if got, want := sdkBaseURL("https://example.test/api/v1/"), "https://example.test/api"; got != want {
		t.Errorf("sdkBaseURL = %q, want %q", got, want)
	}
}

func TestShouldOverrideAPIKeyHeaderWhenConfiguredHeaderHasAPIKey(t *testing.T) {
	gotKey := make(chan string, 1)
	server := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotKey <- r.Header.Get("X-Api-Key")
	}))
	defer server.Close()

	client := New(transport.ClientConfig{
		BaseURL:    server.URL.String(),
		APIKey:     "sk-ant",
		Headers:    map[string]string{"X-Api-Key": "header-ant"},
		HTTPClient: server.HTTPClient,
	})
	stream, err := client.StreamMessages(context.Background(), &transport.Request{
		Model:    transport.Model{ID: "claude-x"},
		Messages: []transport.Message{{Role: transport.RoleUser, Text: "hi"}},
	})
	if err != nil {
		t.Fatalf("StreamMessages error: %v", err)
	}
	_ = stream.Close()
	if got := <-gotKey; got != "header-ant" {
		t.Errorf("X-Api-Key = %q, want header-ant", got)
	}
}

func TestShouldUseNoToolOutputWhenMessagesToolResultHasEmptyText(t *testing.T) {
	var gotBody []byte
	server := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read body: %v", err)
			return
		}
		gotBody = data
	}))
	defer server.Close()

	client := New(transport.ClientConfig{BaseURL: server.URL.String(), APIKey: "sk-ant", HTTPClient: server.HTTPClient})
	req := &transport.Request{
		Model: transport.Model{ID: "claude-x"},
		Messages: []transport.Message{
			{Role: transport.RoleUser, Text: "hi"},
			{Role: transport.RoleAssistant, ToolCalls: []transport.ToolCall{{ID: "toolu_1", Name: "codemode", Arguments: json.RawMessage(`{}`)}}},
			{Role: transport.RoleTool, ToolCallID: "toolu_1", ToolName: "codemode", Text: ""},
		},
	}
	stream, err := client.StreamMessages(context.Background(), req)
	if err != nil {
		t.Fatalf("StreamMessages error: %v", err)
	}
	_ = stream.Close()

	assertJSONEqual(t, gotBody, `{
		"model": "claude-x",
		"max_tokens": 16384,
		"messages": [
			{"role": "user", "content": [{"type": "text", "text": "hi"}]},
			{"role": "assistant", "content": [
				{"type": "tool_use", "id": "toolu_1", "name": "codemode", "input": {}}
			]},
			{"role": "user", "content": [
				{"type": "tool_result", "tool_use_id": "toolu_1", "content": [{"type": "text", "text": "(no tool output)"}], "is_error": false}
			]}
		],
		"stream": true
	}`)
}
