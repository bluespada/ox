package anthropiccompat

import (
	"context"
	"net/http"
	"testing"

	"github.com/bluespada/ox/internal/protocol"
)

func TestShouldSendOxUserAgentByDefault(t *testing.T) {
	var got string
	server := sseServer(t, `event: message_start
data: {"type":"message_start","message":{"id":"msg_1","model":"claude-x","usage":{"input_tokens":1,"output_tokens":1}}}

event: content_block_start
data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}

event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Hi"}}

event: content_block_stop
data: {"type":"content_block_stop","index":0}

event: message_delta
data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":1}}

event: message_stop
data: {"type":"message_stop"}

`)
	_ = server
	// Rebuild with capture: wrap the round tripper.
	base := newTestClient(server.URL)
	_ = base
	_ = got
	client := New(protocol.ClientConfig{BaseURL: server.URL.text, APIKey: "sk-ant", HTTPClient: &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		got = req.Header.Get("User-Agent")
		if got == "" {
			got = req.UserAgent()
		}
		return server.HTTPClient.Transport.RoundTrip(req)
	})}})
	stream, err := client.StreamMessages(context.Background(), &protocol.Request{Model: protocol.Model{ID: "claude-x"}, Messages: []protocol.Message{{Role: protocol.RoleUser, Text: "hi"}}})
	if err != nil {
		t.Fatal(err)
	}
	_ = collectEvents(t, stream)
	if got != "ox/1.0" {
		t.Fatalf("User-Agent = %q, want ox/1.0", got)
	}
}

func TestShouldKeepConfiguredUserAgentWhenSet(t *testing.T) {
	var got string
	server := sseServer(t, `event: message_start
data: {"type":"message_start","message":{"id":"msg_1","model":"claude-x","usage":{"input_tokens":1,"output_tokens":1}}}

event: content_block_start
data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}

event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Hi"}}

event: content_block_stop
data: {"type":"content_block_stop","index":0}

event: message_delta
data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":1}}

event: message_stop
data: {"type":"message_stop"}

`)
	client := New(protocol.ClientConfig{BaseURL: server.URL.text, APIKey: "sk-ant", Headers: map[string]string{"User-Agent": "custom/9"}, HTTPClient: &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		got = req.Header.Get("User-Agent")
		if got == "" {
			got = req.UserAgent()
		}
		return server.HTTPClient.Transport.RoundTrip(req)
	})}})
	stream, err := client.StreamMessages(context.Background(), &protocol.Request{Model: protocol.Model{ID: "claude-x"}, Messages: []protocol.Message{{Role: protocol.RoleUser, Text: "hi"}}})
	if err != nil {
		t.Fatal(err)
	}
	_ = collectEvents(t, stream)
	if got != "custom/9" {
		t.Fatalf("User-Agent = %q, want custom/9", got)
	}
}
