package openaicompat

import (
	"context"
	"net/http"
	"reflect"
	"testing"

	"github.com/bluespada/ox/internal/schema/transport"
)

func TestShouldSumResponsesTotalTokensWhenProviderTotalIsZero(t *testing.T) {
	server := sseServer(t, `event: response.completed
data: {"type":"response.completed","response":{"id":"resp_m","model":"m","status":"completed","usage":{"input_tokens":8,"output_tokens":2,"total_tokens":0,"input_tokens_details":{"cached_tokens":2,"cache_write_tokens":1}}}}

`)
	defer server.Close()

	stream, err := newTestClient(server.URL).StreamResponses(context.Background(), &transport.Request{
		Model:    transport.Model{ID: "m"},
		Messages: []transport.Message{{Role: transport.RoleUser, Text: "hi"}},
	})
	if err != nil {
		t.Fatalf("StreamResponses error: %v", err)
	}
	events := collectEvents(t, stream)
	done := events[len(events)-1]
	if done.Message == nil {
		t.Fatalf("done message = nil, events = %+v", events)
	}
	want := transport.Usage{Input: 5, Output: 2, CacheRead: 2, CacheWrite: 1, TotalTokens: 10}
	if !reflect.DeepEqual(done.Message.Usage, want) {
		t.Errorf("Usage = %+v, want %+v", done.Message.Usage, want)
	}
}

func TestShouldPreferConfiguredAuthorizationHeaderWhenAPIKeyAlsoSet(t *testing.T) {
	gotAuth := make(chan string, 1)
	server := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth <- r.Header.Get("Authorization")
	}))
	defer server.Close()

	client := New(transport.ClientConfig{
		BaseURL:    server.URL.String(),
		APIKey:     "sk-key",
		Headers:    map[string]string{"Authorization": "Bearer header-token"},
		HTTPClient: server.HTTPClient,
	})
	stream, err := client.StreamResponses(context.Background(), &transport.Request{
		Model:    transport.Model{ID: "m"},
		Messages: []transport.Message{{Role: transport.RoleUser, Text: "hi"}},
	})
	if err != nil {
		t.Fatalf("StreamResponses error: %v", err)
	}
	_ = stream.Close()
	if got := <-gotAuth; got != "Bearer header-token" {
		t.Errorf("Authorization = %q, want Bearer header-token", got)
	}
}

func TestShouldKeepZeroReasoningPointerWhenResponsesReportsZeroReasoning(t *testing.T) {
	server := sseServer(t, `event: response.completed
data: {"type":"response.completed","response":{"id":"resp_z","model":"m","status":"completed","usage":{"input_tokens":3,"output_tokens":2,"total_tokens":5,"output_tokens_details":{"reasoning_tokens":0}}}}

`)
	defer server.Close()

	stream, err := newTestClient(server.URL).StreamResponses(context.Background(), &transport.Request{
		Model:    transport.Model{ID: "m"},
		Messages: []transport.Message{{Role: transport.RoleUser, Text: "hi"}},
	})
	if err != nil {
		t.Fatalf("StreamResponses error: %v", err)
	}
	events := collectEvents(t, stream)
	done := events[len(events)-1]
	if done.Message == nil || done.Message.Usage.Reasoning == nil {
		t.Fatalf("Reasoning = %v, want pointer to 0", done.Message)
	}
	if *done.Message.Usage.Reasoning != 0 {
		t.Errorf("Reasoning = %d, want 0", *done.Message.Usage.Reasoning)
	}
}
