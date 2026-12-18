package openaicompat

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/bluespada/ox/internal/providers"
)

func TestShouldEncodeCompletionsRequestWhenConversationHasToolCall(t *testing.T) {
	var gotBody []byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %q, want POST", r.Method)
		}
		if r.URL.Path != "/api/chat/completions" {
			t.Errorf("path = %q, want /api/chat/completions", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer sk-test" {
			t.Errorf("Authorization = %q, want Bearer sk-test", got)
		}
		data, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read body: %v", err)
			return
		}
		gotBody = data
	}))
	defer server.Close()

	temperature := 0.2
	req := &providers.Request{
		Model:  providers.Model{ID: "gpt-5", Reasoning: true, MaxOutput: 500},
		System: "sys",
		Messages: []providers.Message{
			{Role: providers.RoleUser, Text: "hi"},
			{
				Role:      providers.RoleAssistant,
				Text:      "calling",
				ToolCalls: []providers.ToolCall{{ID: "call_1", Name: "codemode", Arguments: json.RawMessage(`{"code":"1"}`)}},
			},
			{Role: providers.RoleTool, ToolCallID: "call_1", ToolName: "codemode", Text: "ok"},
		},
		Tools: []providers.Tool{{
			Name:        "codemode",
			Description: "run js",
			Parameters:  json.RawMessage(`{"type":"object","properties":{"code":{"type":"string"}}}`),
		}},
		Effort:      "high",
		Temperature: &temperature,
	}
	stream, err := newTestClient(server.URL+"/api").StreamCompletions(context.Background(), req)
	if err != nil {
		t.Fatalf("StreamCompletions error: %v", err)
	}
	_ = stream.Close()

	assertJSONEqual(t, gotBody, `{
		"model": "gpt-5",
		"messages": [
			{"role": "system", "content": "sys"},
			{"role": "user", "content": "hi"},
			{
				"role": "assistant",
				"content": "calling",
				"tool_calls": [{
					"id": "call_1",
					"type": "function",
					"function": {"name": "codemode", "arguments": "{\"code\":\"1\"}"}
				}]
			},
			{"role": "tool", "content": "ok", "tool_call_id": "call_1"}
		],
		"tools": [{
			"type": "function",
			"function": {
				"name": "codemode",
				"description": "run js",
				"parameters": {"type": "object", "properties": {"code": {"type": "string"}}}
			}
		}],
		"stream": true,
		"stream_options": {"include_usage": true},
		"max_completion_tokens": 500,
		"temperature": 0.2,
		"reasoning_effort": "high"
	}`)
}

func TestShouldStreamTextDeltasWhenCompletionsServerSendsChunks(t *testing.T) {
	server := sseServer(t, `data: {"id":"chatcmpl-1","model":"gpt-5","choices":[{"index":0,"delta":{"content":"Hi"}}]}

data: {"id":"chatcmpl-1","model":"gpt-5","choices":[{"index":0,"delta":{"content":"!"}}]}

data: {"id":"chatcmpl-1","model":"gpt-5","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}

data: {"id":"chatcmpl-1","model":"gpt-5","choices":[],"usage":{"prompt_tokens":12,"completion_tokens":3,"total_tokens":15,"prompt_tokens_details":{"cached_tokens":2}}}

data: [DONE]

`)
	defer server.Close()

	stream, err := newTestClient(server.URL).StreamCompletions(context.Background(), &providers.Request{
		Model:    providers.Model{ID: "gpt-5"},
		Messages: []providers.Message{{Role: providers.RoleUser, Text: "hi"}},
	})
	if err != nil {
		t.Fatalf("StreamCompletions error: %v", err)
	}
	events := collectEvents(t, stream)
	if len(events) != 3 {
		t.Fatalf("events = %d, want 3: %+v", len(events), events)
	}
	if events[0].Type != providers.EventTextDelta || events[0].Delta != "Hi" {
		t.Errorf("event 0 = %+v, want text delta Hi", events[0])
	}
	if events[1].Type != providers.EventTextDelta || events[1].Delta != "!" {
		t.Errorf("event 1 = %+v, want text delta !", events[1])
	}
	done := events[2]
	if done.Type != providers.EventDone || done.Message == nil {
		t.Fatalf("event 2 = %+v, want done with message", done)
	}
	if done.Message.ID != "chatcmpl-1" || done.Message.Model != "gpt-5" {
		t.Errorf("message id/model = %q/%q, want chatcmpl-1/gpt-5", done.Message.ID, done.Message.Model)
	}
	if done.Message.Text != "Hi!" {
		t.Errorf("Text = %q, want Hi!", done.Message.Text)
	}
	if done.Message.StopReason != providers.StopReasonStop {
		t.Errorf("StopReason = %q, want stop", done.Message.StopReason)
	}
	wantUsage := providers.Usage{Input: 10, Output: 3, CacheRead: 2, CacheWrite: 0, Total: 15}
	if done.Message.Usage != wantUsage {
		t.Errorf("Usage = %+v, want %+v", done.Message.Usage, wantUsage)
	}
}

func TestShouldEmitThinkingAndToolCallWhenCompletionsServerSendsReasoningAndToolCalls(t *testing.T) {
	server := sseServer(t, `data: {"id":"chatcmpl-2","model":"gpt-5","choices":[{"index":0,"delta":{"reasoning_content":"think","reasoning":"think"}}]}

data: {"id":"chatcmpl-2","model":"gpt-5","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"codemode","arguments":"{\"code\":"}}]}}]}

data: {"id":"chatcmpl-2","model":"gpt-5","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"\"1\"}"}}]}}]}

data: {"id":"chatcmpl-2","model":"gpt-5","choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}

data: [DONE]

`)
	defer server.Close()

	stream, err := newTestClient(server.URL).StreamCompletions(context.Background(), &providers.Request{
		Model:    providers.Model{ID: "gpt-5", Reasoning: true},
		Messages: []providers.Message{{Role: providers.RoleUser, Text: "hi"}},
		Effort:   "high",
	})
	if err != nil {
		t.Fatalf("StreamCompletions error: %v", err)
	}
	events := collectEvents(t, stream)
	if len(events) != 3 {
		t.Fatalf("events = %d, want 3: %+v", len(events), events)
	}
	if events[0].Type != providers.EventThinkingDelta || events[0].Delta != "think" {
		t.Errorf("event 0 = %+v, want single thinking delta think", events[0])
	}
	call := events[1]
	if call.Type != providers.EventToolCall || call.ToolCall == nil {
		t.Fatalf("event 1 = %+v, want tool call", call)
	}
	if call.ToolCall.ID != "call_1" || call.ToolCall.Name != "codemode" {
		t.Errorf("ToolCall id/name = %q/%q, want call_1/codemode", call.ToolCall.ID, call.ToolCall.Name)
	}
	if string(call.ToolCall.Arguments) != `{"code":"1"}` {
		t.Errorf("Arguments = %s, want {\"code\":\"1\"}", call.ToolCall.Arguments)
	}
	done := events[2]
	if done.Type != providers.EventDone || done.Message == nil {
		t.Fatalf("event 2 = %+v, want done with message", done)
	}
	if done.Message.Thinking != "think" || done.Message.Text != "" {
		t.Errorf("Thinking/Text = %q/%q, want think/empty", done.Message.Thinking, done.Message.Text)
	}
	if done.Message.StopReason != providers.StopReasonToolUse {
		t.Errorf("StopReason = %q, want toolUse", done.Message.StopReason)
	}
	if len(done.Message.ToolCalls) != 1 || string(done.Message.ToolCalls[0].Arguments) != `{"code":"1"}` {
		t.Errorf("ToolCalls = %+v, want one call with arguments {\"code\":\"1\"}", done.Message.ToolCalls)
	}
}

func TestShouldMapLengthWhenCompletionsFinishReasonIsLength(t *testing.T) {
	server := sseServer(t, `data: {"id":"chatcmpl-4","choices":[{"index":0,"delta":{},"finish_reason":"length"}]}

data: [DONE]

`)
	defer server.Close()

	stream, err := newTestClient(server.URL).StreamCompletions(context.Background(), &providers.Request{
		Model:    providers.Model{ID: "gpt-5"},
		Messages: []providers.Message{{Role: providers.RoleUser, Text: "hi"}},
	})
	if err != nil {
		t.Fatalf("StreamCompletions error: %v", err)
	}
	events := collectEvents(t, stream)
	if len(events) != 1 || events[0].Type != providers.EventDone || events[0].Message == nil {
		t.Fatalf("events = %+v, want one done event", events)
	}
	if events[0].Message.StopReason != providers.StopReasonLength {
		t.Errorf("StopReason = %q, want length", events[0].Message.StopReason)
	}
}

func TestShouldReportErrorWhenCompletionsFinishReasonIsContentFilter(t *testing.T) {
	server := sseServer(t, `data: {"id":"chatcmpl-3","choices":[{"index":0,"delta":{},"finish_reason":"content_filter"}]}

data: [DONE]

`)
	defer server.Close()

	stream, err := newTestClient(server.URL).StreamCompletions(context.Background(), &providers.Request{
		Model:    providers.Model{ID: "gpt-5"},
		Messages: []providers.Message{{Role: providers.RoleUser, Text: "hi"}},
	})
	if err != nil {
		t.Fatalf("StreamCompletions error: %v", err)
	}
	events := collectEvents(t, stream)
	if len(events) != 1 || events[0].Type != providers.EventError {
		t.Fatalf("events = %+v, want one error event", events)
	}
	if events[0].Error != "Provider finish_reason: content_filter" {
		t.Errorf("Error = %q, want Provider finish_reason: content_filter", events[0].Error)
	}
	if events[0].Message == nil || events[0].Message.StopReason != providers.StopReasonError {
		t.Errorf("Message = %+v, want stop reason error", events[0].Message)
	}
}

func TestShouldReportErrorWhenCompletionsServerSendsErrorChunk(t *testing.T) {
	server := sseServer(t, `data: {"error":{"message":"rate limit exceeded","type":"rate_limit_error"}}

`)
	defer server.Close()

	stream, err := newTestClient(server.URL).StreamCompletions(context.Background(), &providers.Request{
		Model:    providers.Model{ID: "gpt-5"},
		Messages: []providers.Message{{Role: providers.RoleUser, Text: "hi"}},
	})
	if err != nil {
		t.Fatalf("StreamCompletions error: %v", err)
	}
	events := collectEvents(t, stream)
	if len(events) != 1 || events[0].Type != providers.EventError {
		t.Fatalf("events = %+v, want one error event", events)
	}
	if events[0].Error != "rate limit exceeded" {
		t.Errorf("Error = %q, want rate limit exceeded", events[0].Error)
	}
	if events[0].Message == nil || events[0].Message.StopReason != providers.StopReasonError {
		t.Errorf("Message = %+v, want stop reason error", events[0].Message)
	}
}

func TestShouldReturnAPIErrorWhenCompletionsServerRejectsRequest(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, "upstream failed")
	}))
	defer server.Close()

	_, err := newTestClient(server.URL).StreamCompletions(context.Background(), &providers.Request{
		Model:    providers.Model{ID: "gpt-5"},
		Messages: []providers.Message{{Role: providers.RoleUser, Text: "hi"}},
	})
	var apiErr *providers.APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("error = %v, want *providers.APIError", err)
	}
	if apiErr.StatusCode != http.StatusInternalServerError || apiErr.Body != "upstream failed" {
		t.Errorf("APIError = %+v, want 500 upstream failed", *apiErr)
	}
}

func TestShouldReturnStreamIncompleteWhenCompletionsStreamEndsWithoutFinishReason(t *testing.T) {
	server := sseServer(t, `data: {"id":"chatcmpl-5","choices":[{"index":0,"delta":{"content":"partial"}}]}

`)
	defer server.Close()

	stream, err := newTestClient(server.URL).StreamCompletions(context.Background(), &providers.Request{
		Model:    providers.Model{ID: "gpt-5"},
		Messages: []providers.Message{{Role: providers.RoleUser, Text: "hi"}},
	})
	if err != nil {
		t.Fatalf("StreamCompletions error: %v", err)
	}
	defer func() { _ = stream.Close() }()
	ev, err := stream.Next()
	if err != nil || ev.Type != providers.EventTextDelta {
		t.Fatalf("first Next = %+v, %v, want text delta", ev, err)
	}
	_, err = stream.Next()
	if !errors.Is(err, providers.ErrStreamIncomplete) {
		t.Errorf("second Next error = %v, want ErrStreamIncomplete", err)
	}
}
