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

func TestShouldEncodeResponsesRequestWhenConversationHasToolCall(t *testing.T) {
	var gotBody []byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %q, want POST", r.Method)
		}
		if r.URL.Path != "/api/responses" {
			t.Errorf("path = %q, want /api/responses", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer sk-test" {
			t.Errorf("Authorization = %q, want Bearer sk-test", got)
		}
		if got := r.Header.Get("X-Custom"); got != "custom-value" {
			t.Errorf("X-Custom = %q, want custom-value", got)
		}
		data, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read body: %v", err)
			return
		}
		gotBody = data
	}))
	defer server.Close()

	client := New(providers.ClientConfig{
		BaseURL: server.URL + "/api",
		APIKey:  "sk-test",
		Headers: map[string]string{"X-Custom": "custom-value"},
	})
	req := &providers.Request{
		Model:  providers.Model{ID: "gpt-5", Reasoning: true, MaxOutput: 1000},
		System: "system prompt",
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
		Effort: "high",
	}
	stream, err := client.StreamResponses(context.Background(), req)
	if err != nil {
		t.Fatalf("StreamResponses error: %v", err)
	}
	_ = stream.Close()

	assertJSONEqual(t, gotBody, `{
		"model": "gpt-5",
		"instructions": "system prompt",
		"input": [
			{"role": "user", "content": "hi"},
			{"role": "assistant", "content": "calling"},
			{"type": "function_call", "call_id": "call_1", "name": "codemode", "arguments": "{\"code\":\"1\"}"},
			{"type": "function_call_output", "call_id": "call_1", "output": "ok"}
		],
		"tools": [{
			"type": "function",
			"name": "codemode",
			"description": "run js",
			"parameters": {"type": "object", "properties": {"code": {"type": "string"}}},
			"strict": false
		}],
		"stream": true,
		"store": false,
		"max_output_tokens": 1000,
		"reasoning": {"effort": "high", "summary": "auto"}
	}`)
}

func TestShouldStreamTextDeltasWhenResponsesServerSendsOutputText(t *testing.T) {
	server := sseServer(t, `event: response.created
data: {"type":"response.created","response":{"id":"resp_1","status":"in_progress"}}

event: response.output_item.added
data: {"type":"response.output_item.added","output_index":0,"item":{"type":"message","id":"msg_1"}}

event: response.output_text.delta
data: {"type":"response.output_text.delta","output_index":0,"delta":"Hello"}

event: response.output_text.delta
data: {"type":"response.output_text.delta","output_index":0,"delta":" world"}

event: response.output_item.done
data: {"type":"response.output_item.done","output_index":0,"item":{"type":"message","id":"msg_1","content":[{"type":"output_text","text":"Hello world"}]}}

event: response.completed
data: {"type":"response.completed","response":{"id":"resp_1","model":"gpt-5","status":"completed","usage":{"input_tokens":12,"output_tokens":3,"total_tokens":15,"input_tokens_details":{"cached_tokens":2}}}}

`)
	defer server.Close()

	stream, err := newTestClient(server.URL).StreamResponses(context.Background(), &providers.Request{
		Model:    providers.Model{ID: "gpt-5"},
		Messages: []providers.Message{{Role: providers.RoleUser, Text: "hi"}},
	})
	if err != nil {
		t.Fatalf("StreamResponses error: %v", err)
	}
	events := collectEvents(t, stream)
	if len(events) != 3 {
		t.Fatalf("events = %d, want 3: %+v", len(events), events)
	}
	if events[0].Type != providers.EventTextDelta || events[0].Delta != "Hello" {
		t.Errorf("event 0 = %+v, want text delta Hello", events[0])
	}
	if events[1].Type != providers.EventTextDelta || events[1].Delta != " world" {
		t.Errorf("event 1 = %+v, want text delta ' world'", events[1])
	}
	done := events[2]
	if done.Type != providers.EventDone || done.Message == nil {
		t.Fatalf("event 2 = %+v, want done with message", done)
	}
	if done.Message.ID != "resp_1" || done.Message.Model != "gpt-5" {
		t.Errorf("message id/model = %q/%q, want resp_1/gpt-5", done.Message.ID, done.Message.Model)
	}
	if done.Message.Text != "Hello world" {
		t.Errorf("Text = %q, want Hello world", done.Message.Text)
	}
	if done.Message.StopReason != providers.StopReasonStop {
		t.Errorf("StopReason = %q, want stop", done.Message.StopReason)
	}
	wantUsage := providers.Usage{Input: 10, Output: 3, CacheRead: 2, CacheWrite: 0, Total: 15}
	if done.Message.Usage != wantUsage {
		t.Errorf("Usage = %+v, want %+v", done.Message.Usage, wantUsage)
	}
}

func TestShouldEmitThinkingDeltasWhenResponsesServerSendsReasoningSummary(t *testing.T) {
	server := sseServer(t, `event: response.output_item.added
data: {"type":"response.output_item.added","output_index":0,"item":{"type":"reasoning","id":"rs_1"}}

event: response.reasoning_summary_text.delta
data: {"type":"response.reasoning_summary_text.delta","output_index":0,"delta":"Think"}

event: response.reasoning_summary_text.delta
data: {"type":"response.reasoning_summary_text.delta","output_index":0,"delta":"ing"}

event: response.output_item.done
data: {"type":"response.output_item.done","output_index":0,"item":{"type":"reasoning","id":"rs_1","summary":[{"type":"summary_text","text":"Thinking"}]}}

event: response.output_item.added
data: {"type":"response.output_item.added","output_index":1,"item":{"type":"message","id":"msg_1"}}

event: response.output_text.delta
data: {"type":"response.output_text.delta","output_index":1,"delta":"Answer"}

event: response.output_item.done
data: {"type":"response.output_item.done","output_index":1,"item":{"type":"message","id":"msg_1","content":[{"type":"output_text","text":"Answer"}]}}

event: response.completed
data: {"type":"response.completed","response":{"id":"resp_1","status":"completed","usage":{"input_tokens":4,"output_tokens":2,"total_tokens":6}}}

`)
	defer server.Close()

	stream, err := newTestClient(server.URL).StreamResponses(context.Background(), &providers.Request{
		Model:    providers.Model{ID: "gpt-5", Reasoning: true},
		Messages: []providers.Message{{Role: providers.RoleUser, Text: "hi"}},
		Effort:   "high",
	})
	if err != nil {
		t.Fatalf("StreamResponses error: %v", err)
	}
	events := collectEvents(t, stream)
	if len(events) != 4 {
		t.Fatalf("events = %d, want 4: %+v", len(events), events)
	}
	if events[0].Type != providers.EventThinkingDelta || events[0].Delta != "Think" {
		t.Errorf("event 0 = %+v, want thinking delta Think", events[0])
	}
	if events[1].Type != providers.EventThinkingDelta || events[1].Delta != "ing" {
		t.Errorf("event 1 = %+v, want thinking delta ing", events[1])
	}
	if events[2].Type != providers.EventTextDelta || events[2].Delta != "Answer" {
		t.Errorf("event 2 = %+v, want text delta Answer", events[2])
	}
	if events[3].Type != providers.EventDone || events[3].Message == nil {
		t.Fatalf("event 3 = %+v, want done with message", events[3])
	}
	if events[3].Message.Thinking != "Thinking" {
		t.Errorf("Thinking = %q, want Thinking", events[3].Message.Thinking)
	}
	if events[3].Message.Text != "Answer" {
		t.Errorf("Text = %q, want Answer", events[3].Message.Text)
	}
}

func TestShouldEmitToolCallWhenResponsesStreamCompletesFunctionCall(t *testing.T) {
	server := sseServer(t, `event: response.output_item.added
data: {"type":"response.output_item.added","output_index":0,"item":{"type":"function_call","id":"fc_1","call_id":"call_1","name":"codemode"}}

event: response.function_call_arguments.delta
data: {"type":"response.function_call_arguments.delta","output_index":0,"delta":"{\"code\":"}

event: response.function_call_arguments.delta
data: {"type":"response.function_call_arguments.delta","output_index":0,"delta":"\"1\"}"}

event: response.function_call_arguments.done
data: {"type":"response.function_call_arguments.done","output_index":0,"arguments":"{\"code\":\"1\"}"}

event: response.output_item.done
data: {"type":"response.output_item.done","output_index":0,"item":{"type":"function_call","id":"fc_1","call_id":"call_1","name":"codemode","arguments":"{\"code\":\"1\"}"}}

event: response.completed
data: {"type":"response.completed","response":{"id":"resp_1","status":"completed","usage":{"input_tokens":8,"output_tokens":4,"total_tokens":12}}}

`)
	defer server.Close()

	stream, err := newTestClient(server.URL).StreamResponses(context.Background(), &providers.Request{
		Model:    providers.Model{ID: "gpt-5"},
		Messages: []providers.Message{{Role: providers.RoleUser, Text: "hi"}},
	})
	if err != nil {
		t.Fatalf("StreamResponses error: %v", err)
	}
	events := collectEvents(t, stream)
	if len(events) != 2 {
		t.Fatalf("events = %d, want 2: %+v", len(events), events)
	}
	call := events[0]
	if call.Type != providers.EventToolCall || call.ToolCall == nil {
		t.Fatalf("event 0 = %+v, want tool call", call)
	}
	if call.ToolCall.ID != "call_1" || call.ToolCall.Name != "codemode" {
		t.Errorf("ToolCall id/name = %q/%q, want call_1/codemode", call.ToolCall.ID, call.ToolCall.Name)
	}
	if string(call.ToolCall.Arguments) != `{"code":"1"}` {
		t.Errorf("Arguments = %s, want {\"code\":\"1\"}", call.ToolCall.Arguments)
	}
	if call.ToolCall.ArgumentsError != "" {
		t.Errorf("ArgumentsError = %q, want empty", call.ToolCall.ArgumentsError)
	}
	done := events[1]
	if done.Type != providers.EventDone || done.Message == nil {
		t.Fatalf("event 1 = %+v, want done with message", done)
	}
	if done.Message.StopReason != providers.StopReasonToolUse {
		t.Errorf("StopReason = %q, want toolUse", done.Message.StopReason)
	}
	if len(done.Message.ToolCalls) != 1 {
		t.Fatalf("ToolCalls = %d, want 1", len(done.Message.ToolCalls))
	}
	if string(done.Message.ToolCalls[0].Arguments) != `{"code":"1"}` {
		t.Errorf("message tool arguments = %s, want {\"code\":\"1\"}", done.Message.ToolCalls[0].Arguments)
	}
}

func TestShouldEmitToolCallWhenResponsesStreamOmitsOutputItemDone(t *testing.T) {
	server := sseServer(t, `event: response.output_item.added
data: {"type":"response.output_item.added","output_index":0,"item":{"type":"function_call","id":"fc_2","call_id":"call_2","name":"codemode"}}

event: response.function_call_arguments.delta
data: {"type":"response.function_call_arguments.delta","output_index":0,"delta":"{\"code\":\"2\"}"}

event: response.completed
data: {"type":"response.completed","response":{"id":"resp_2","status":"completed","usage":{"input_tokens":3,"output_tokens":2,"total_tokens":5}}}

`)
	defer server.Close()

	stream, err := newTestClient(server.URL).StreamResponses(context.Background(), &providers.Request{
		Model:    providers.Model{ID: "gpt-5"},
		Messages: []providers.Message{{Role: providers.RoleUser, Text: "hi"}},
	})
	if err != nil {
		t.Fatalf("StreamResponses error: %v", err)
	}
	events := collectEvents(t, stream)
	if len(events) != 2 || events[0].Type != providers.EventToolCall || events[0].ToolCall == nil {
		t.Fatalf("events = %+v, want tool call then done", events)
	}
	if string(events[0].ToolCall.Arguments) != `{"code":"2"}` {
		t.Errorf("Arguments = %s, want {\"code\":\"2\"}", events[0].ToolCall.Arguments)
	}
	if events[1].Type != providers.EventDone || events[1].Message == nil {
		t.Fatalf("event 1 = %+v, want done", events[1])
	}
	if events[1].Message.StopReason != providers.StopReasonToolUse {
		t.Errorf("StopReason = %q, want toolUse", events[1].Message.StopReason)
	}
}

func TestShouldMapLengthWhenResponsesStreamIsIncompleteWithMaxOutputTokens(t *testing.T) {
	server := sseServer(t, `event: response.incomplete
data: {"type":"response.incomplete","response":{"id":"resp_1","status":"incomplete","incomplete_details":{"reason":"max_output_tokens"},"usage":{"input_tokens":5,"output_tokens":10,"total_tokens":15}}}

`)
	defer server.Close()

	stream, err := newTestClient(server.URL).StreamResponses(context.Background(), &providers.Request{
		Model:    providers.Model{ID: "gpt-5"},
		Messages: []providers.Message{{Role: providers.RoleUser, Text: "hi"}},
	})
	if err != nil {
		t.Fatalf("StreamResponses error: %v", err)
	}
	events := collectEvents(t, stream)
	if len(events) != 1 {
		t.Fatalf("events = %d, want 1: %+v", len(events), events)
	}
	if events[0].Type != providers.EventDone || events[0].Message == nil {
		t.Fatalf("event 0 = %+v, want done with message", events[0])
	}
	if events[0].Message.StopReason != providers.StopReasonLength {
		t.Errorf("StopReason = %q, want length", events[0].Message.StopReason)
	}
}

func TestShouldReportErrorWhenResponsesStreamIsIncompleteForContentFilter(t *testing.T) {
	server := sseServer(t, `event: response.incomplete
data: {"type":"response.incomplete","response":{"id":"resp_1","status":"incomplete","incomplete_details":{"reason":"content_filter"}}}

`)
	defer server.Close()

	stream, err := newTestClient(server.URL).StreamResponses(context.Background(), &providers.Request{
		Model:    providers.Model{ID: "gpt-5"},
		Messages: []providers.Message{{Role: providers.RoleUser, Text: "hi"}},
	})
	if err != nil {
		t.Fatalf("StreamResponses error: %v", err)
	}
	events := collectEvents(t, stream)
	if len(events) != 1 {
		t.Fatalf("events = %d, want 1: %+v", len(events), events)
	}
	if events[0].Type != providers.EventError {
		t.Fatalf("event type = %q, want error", events[0].Type)
	}
	if events[0].Error != "response incomplete: content_filter" {
		t.Errorf("Error = %q, want response incomplete: content_filter", events[0].Error)
	}
	if events[0].Message == nil || events[0].Message.StopReason != providers.StopReasonError {
		t.Errorf("Message = %+v, want stop reason error", events[0].Message)
	}
}

func TestShouldReportErrorWhenResponsesStreamEmitsErrorEvent(t *testing.T) {
	server := sseServer(t, `event: error
data: {"type":"error","code":"server_error","message":"boom"}

`)
	defer server.Close()

	stream, err := newTestClient(server.URL).StreamResponses(context.Background(), &providers.Request{
		Model:    providers.Model{ID: "gpt-5"},
		Messages: []providers.Message{{Role: providers.RoleUser, Text: "hi"}},
	})
	if err != nil {
		t.Fatalf("StreamResponses error: %v", err)
	}
	events := collectEvents(t, stream)
	if len(events) != 1 || events[0].Type != providers.EventError {
		t.Fatalf("events = %+v, want one error event", events)
	}
	if events[0].Error != "server_error: boom" {
		t.Errorf("Error = %q, want server_error: boom", events[0].Error)
	}
}

func TestShouldReportErrorWhenResponsesStreamFails(t *testing.T) {
	server := sseServer(t, `event: response.failed
data: {"type":"response.failed","response":{"id":"resp_1","status":"failed","error":{"code":"overloaded","message":"try later"}}}

`)
	defer server.Close()

	stream, err := newTestClient(server.URL).StreamResponses(context.Background(), &providers.Request{
		Model:    providers.Model{ID: "gpt-5"},
		Messages: []providers.Message{{Role: providers.RoleUser, Text: "hi"}},
	})
	if err != nil {
		t.Fatalf("StreamResponses error: %v", err)
	}
	events := collectEvents(t, stream)
	if len(events) != 1 || events[0].Type != providers.EventError {
		t.Fatalf("events = %+v, want one error event", events)
	}
	if events[0].Error != "overloaded: try later" {
		t.Errorf("Error = %q, want overloaded: try later", events[0].Error)
	}
}

func TestShouldReturnAPIErrorWhenResponsesServerRejectsRequest(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, "rate limited")
	}))
	defer server.Close()

	_, err := newTestClient(server.URL).StreamResponses(context.Background(), &providers.Request{
		Model:    providers.Model{ID: "gpt-5"},
		Messages: []providers.Message{{Role: providers.RoleUser, Text: "hi"}},
	})
	var apiErr *providers.APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("error = %v, want *providers.APIError", err)
	}
	if apiErr.StatusCode != http.StatusTooManyRequests || apiErr.Body != "rate limited" {
		t.Errorf("APIError = %+v, want 429 rate limited", *apiErr)
	}
}

func TestShouldReturnStreamIncompleteWhenResponsesStreamEndsWithoutTerminalEvent(t *testing.T) {
	server := sseServer(t, `event: response.output_item.added
data: {"type":"response.output_item.added","output_index":0,"item":{"type":"message","id":"msg_1"}}

event: response.output_text.delta
data: {"type":"response.output_text.delta","output_index":0,"delta":"partial"}

`)
	defer server.Close()

	stream, err := newTestClient(server.URL).StreamResponses(context.Background(), &providers.Request{
		Model:    providers.Model{ID: "gpt-5"},
		Messages: []providers.Message{{Role: providers.RoleUser, Text: "hi"}},
	})
	if err != nil {
		t.Fatalf("StreamResponses error: %v", err)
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

func TestShouldReturnMissingAPIKeyWhenResponsesClientHasNoAuth(t *testing.T) {
	client := New(providers.ClientConfig{BaseURL: "http://example.invalid"})
	_, err := client.StreamResponses(context.Background(), &providers.Request{
		Model:    providers.Model{ID: "gpt-5"},
		Messages: []providers.Message{{Role: providers.RoleUser, Text: "hi"}},
	})
	if !errors.Is(err, providers.ErrMissingAPIKey) {
		t.Errorf("error = %v, want ErrMissingAPIKey", err)
	}
}

func TestShouldReturnMissingBaseURLWhenResponsesBaseURLIsEmpty(t *testing.T) {
	client := New(providers.ClientConfig{APIKey: "sk-test"})
	_, err := client.StreamResponses(context.Background(), &providers.Request{
		Model:    providers.Model{ID: "gpt-5"},
		Messages: []providers.Message{{Role: providers.RoleUser, Text: "hi"}},
	})
	if !errors.Is(err, providers.ErrMissingBaseURL) {
		t.Errorf("error = %v, want ErrMissingBaseURL", err)
	}
}

func TestShouldAllowHeaderAuthWhenResponsesAPIKeyIsEmpty(t *testing.T) {
	gotAuth := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth <- r.Header.Get("Authorization")
	}))
	defer server.Close()

	client := New(providers.ClientConfig{
		BaseURL: server.URL,
		Headers: map[string]string{"Authorization": "Bearer header-token"},
	})
	stream, err := client.StreamResponses(context.Background(), &providers.Request{
		Model:    providers.Model{ID: "gpt-5"},
		Messages: []providers.Message{{Role: providers.RoleUser, Text: "hi"}},
	})
	if err != nil {
		t.Fatalf("StreamResponses error: %v", err)
	}
	_ = stream.Close()
	if got := <-gotAuth; got != "Bearer header-token" {
		t.Errorf("Authorization = %q, want Bearer header-token", got)
	}
}
