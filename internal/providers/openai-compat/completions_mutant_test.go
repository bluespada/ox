package openaicompat

import (
	"context"
	"reflect"
	"testing"

	eventkeys "github.com/bluespada/ox/internal/schema/events"
	"github.com/bluespada/ox/internal/schema/transport"
)

func TestShouldClampCompletionsInputToZeroWhenCacheExceedsPrompt(t *testing.T) {
	server := sseServer(t, `data: {"id":"chatcmpl-m1","model":"m","choices":[{"index":0,"delta":{"content":"Hi"},"finish_reason":"stop"}],"usage":{"prompt_tokens":2,"completion_tokens":4,"total_tokens":6,"prompt_tokens_details":{"cached_tokens":5,"cache_write_tokens":3}}}

data: [DONE]

`)
	defer server.Close()

	stream, err := newTestClient(server.URL).StreamCompletions(context.Background(), &transport.Request{
		Model:    transport.Model{ID: "m"},
		Messages: []transport.Message{{Role: transport.RoleUser, Text: "hi"}},
	})
	if err != nil {
		t.Fatalf("StreamCompletions error: %v", err)
	}
	events := collectEvents(t, stream)
	done := events[len(events)-1]
	if done.Message == nil {
		t.Fatalf("done message = nil, events = %+v", events)
	}
	want := transport.Usage{Input: 0, Output: 4, CacheRead: 5, CacheWrite: 3, TotalTokens: 12}
	if !reflect.DeepEqual(done.Message.Usage, want) {
		t.Errorf("Usage = %+v, want %+v", done.Message.Usage, want)
	}
}

func TestShouldReportArgumentsErrorWhenCompletionsToolArgumentsInvalidJSON(t *testing.T) {
	server := sseServer(t, `data: {"id":"chatcmpl-m2","model":"m","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"codemode","arguments":"{bad"}}]}}]}

data: {"id":"chatcmpl-m2","model":"m","choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}

data: [DONE]

`)
	defer server.Close()

	stream, err := newTestClient(server.URL).StreamCompletions(context.Background(), &transport.Request{
		Model:    transport.Model{ID: "m"},
		Messages: []transport.Message{{Role: transport.RoleUser, Text: "hi"}},
	})
	if err != nil {
		t.Fatalf("StreamCompletions error: %v", err)
	}
	events := collectEvents(t, stream)
	if len(events) != 2 || events[0].Type != eventkeys.EventToolCall || events[0].ToolCall == nil {
		t.Fatalf("events = %+v, want tool call then done", events)
	}
	call := events[0].ToolCall
	if string(call.Arguments) != `{}` {
		t.Errorf("Arguments = %s, want {}", call.Arguments)
	}
	if call.ArgumentsError != "invalid tool call arguments: {bad" {
		t.Errorf("ArgumentsError = %q, want invalid tool call arguments: {bad", call.ArgumentsError)
	}
}
