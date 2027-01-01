package openaicompat

import (
	"context"
	"net/http"
	"testing"

	"github.com/bluespada/ox/internal/protocol"
)

func captureUA(server *testServer, headers map[string]string) (*Client, *string) {
	got := new(string)
	client := New(protocol.ClientConfig{BaseURL: server.URL.withPath("/api").String(), APIKey: "sk-test", Headers: headers, HTTPClient: &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		*got = req.Header.Get("User-Agent")
		if *got == "" {
			*got = req.UserAgent()
		}
		return server.HTTPClient.Transport.RoundTrip(req)
	})}})
	return client, got
}

func TestShouldSendOxUserAgentByDefault(t *testing.T) {
	server := sseServer(t, `data: {"id":"chatcmpl-1","model":"gpt-5","choices":[{"index":0,"delta":{"content":"Hi"}}]}

data: {"id":"chatcmpl-1","model":"gpt-5","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}

data: {"id":"chatcmpl-1","model":"gpt-5","choices":[],"usage":{"prompt_tokens":1,"completion_tokens":1}}

data: [DONE]

`)
	client, got := captureUA(server, nil)
	stream, err := client.StreamCompletions(context.Background(), &protocol.Request{Model: protocol.Model{ID: "gpt-5"}, Messages: []protocol.Message{{Role: protocol.RoleUser, Text: "hi"}}})
	if err != nil {
		t.Fatal(err)
	}
	_ = collectEvents(t, stream)
	if *got != "ox/1.0" {
		t.Fatalf("User-Agent = %q, want ox/1.0", *got)
	}
}

func TestShouldKeepConfiguredUserAgentWhenSet(t *testing.T) {
	server := sseServer(t, `data: {"id":"chatcmpl-1","model":"gpt-5","choices":[{"index":0,"delta":{"content":"Hi"}}]}

data: {"id":"chatcmpl-1","model":"gpt-5","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}

data: {"id":"chatcmpl-1","model":"gpt-5","choices":[],"usage":{"prompt_tokens":1,"completion_tokens":1}}

data: [DONE]

`)
	client, got := captureUA(server, map[string]string{"User-Agent": "custom/9"})
	stream, err := client.StreamCompletions(context.Background(), &protocol.Request{Model: protocol.Model{ID: "gpt-5"}, Messages: []protocol.Message{{Role: protocol.RoleUser, Text: "hi"}}})
	if err != nil {
		t.Fatal(err)
	}
	_ = collectEvents(t, stream)
	if *got != "custom/9" {
		t.Fatalf("User-Agent = %q, want custom/9", *got)
	}
}
