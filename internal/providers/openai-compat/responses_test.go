package openaicompat

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"testing"

	eventkeys "github.com/bluespada/ox/internal/schema/events"
	"github.com/bluespada/ox/internal/schema/transport"
)

func TestShouldEncodeResponsesRequestWhenConversationHasToolCall(t *testing.T) {
	var gotBody []byte
	server := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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

	client := New(transport.ClientConfig{
		BaseURL:    server.URL.withPath("/api").String(),
		APIKey:     "sk-test",
		Headers:    map[string]string{"X-Custom": "custom-value"},
		HTTPClient: server.HTTPClient,
	})
	req := &transport.Request{
		Model:  transport.Model{ID: "gpt-5", Reasoning: true, MaxOutput: 1000},
		System: "system prompt",
		Messages: []transport.Message{
			{Role: transport.RoleUser, Text: "hi"},
			{
				Role:      transport.RoleAssistant,
				Text:      "calling",
				ToolCalls: []transport.ToolCall{{ID: "call_1", Name: "codemode", Arguments: json.RawMessage(`{"code":"1"}`)}},
			},
			{Role: transport.RoleTool, ToolCallID: "call_1", ToolName: "codemode", Text: "ok"},
		},
		Tools: []transport.Tool{{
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

	stream, err := newTestClient(server.URL).StreamResponses(context.Background(), &transport.Request{
		Model:    transport.Model{ID: "gpt-5"},
		Messages: []transport.Message{{Role: transport.RoleUser, Text: "hi"}},
	})
	if err != nil {
		t.Fatalf("StreamResponses error: %v", err)
	}
	events := collectEvents(t, stream)
	if len(events) != 3 {
		t.Fatalf("events = %d, want 3: %+v", len(events), events)
	}
	if events[0].Type != eventkeys.EventTextDelta || events[0].Delta != "Hello" {
		t.Errorf("event 0 = %+v, want text delta Hello", events[0])
	}
	if events[1].Type != eventkeys.EventTextDelta || events[1].Delta != " world" {
		t.Errorf("event 1 = %+v, want text delta ' world'", events[1])
	}
	done := events[2]
	if done.Type != eventkeys.EventDone || done.Message == nil {
		t.Fatalf("event 2 = %+v, want done with message", done)
	}
	if done.Message.ID != "resp_1" || done.Message.Model != "gpt-5" {
		t.Errorf("message id/model = %q/%q, want resp_1/gpt-5", done.Message.ID, done.Message.Model)
	}
	if done.Message.Text != "Hello world" {
		t.Errorf("Text = %q, want Hello world", done.Message.Text)
	}
	if done.Message.StopReason != transport.StopReasonStop {
		t.Errorf("StopReason = %q, want stop", done.Message.StopReason)
	}
	wantUsage := transport.Usage{Input: 10, Output: 3, CacheRead: 2, TotalTokens: 15}
	if !reflect.DeepEqual(done.Message.Usage, wantUsage) {
		t.Errorf("Usage = %+v, want %+v", done.Message.Usage, wantUsage)
	}
}

func TestShouldEmitReasoningDeltasWhenResponsesServerSendsReasoningSummary(t *testing.T) {
	server := sseServer(t, `event: response.output_item.added
data: {"type":"response.output_item.added","output_index":0,"item":{"type":"reasoning","id":"rs_1"}}

event: response.reasoning_summary_text.delta
data: {"type":"response.reasoning_summary_text.delta","output_index":0,"delta":"Reason"}

event: response.reasoning_summary_text.delta
data: {"type":"response.reasoning_summary_text.delta","output_index":0,"delta":"ing"}

event: response.output_item.done
data: {"type":"response.output_item.done","output_index":0,"item":{"type":"reasoning","id":"rs_1","summary":[{"type":"summary_text","text":"Reasoning"}]}}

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

	stream, err := newTestClient(server.URL).StreamResponses(context.Background(), &transport.Request{
		Model:    transport.Model{ID: "gpt-5", Reasoning: true},
		Messages: []transport.Message{{Role: transport.RoleUser, Text: "hi"}},
		Effort:   "high",
	})
	if err != nil {
		t.Fatalf("StreamResponses error: %v", err)
	}
	events := collectEvents(t, stream)
	if len(events) != 4 {
		t.Fatalf("events = %d, want 4: %+v", len(events), events)
	}
	if events[0].Type != eventkeys.EventReasoningDelta || events[0].Delta != "Reason" {
		t.Errorf("event 0 = %+v, want reasoning delta Reason", events[0])
	}
	if events[1].Type != eventkeys.EventReasoningDelta || events[1].Delta != "ing" {
		t.Errorf("event 1 = %+v, want reasoning delta ing", events[1])
	}
	if events[2].Type != eventkeys.EventTextDelta || events[2].Delta != "Answer" {
		t.Errorf("event 2 = %+v, want text delta Answer", events[2])
	}
	if events[3].Type != eventkeys.EventDone || events[3].Message == nil {
		t.Fatalf("event 3 = %+v, want done with message", events[3])
	}
	if events[3].Message.Reasoning != "Reasoning" {
		t.Errorf("Reasoning = %q, want Reasoning", events[3].Message.Reasoning)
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

	stream, err := newTestClient(server.URL).StreamResponses(context.Background(), &transport.Request{
		Model:    transport.Model{ID: "gpt-5"},
		Messages: []transport.Message{{Role: transport.RoleUser, Text: "hi"}},
	})
	if err != nil {
		t.Fatalf("StreamResponses error: %v", err)
	}
	events := collectEvents(t, stream)
	if len(events) != 2 {
		t.Fatalf("events = %d, want 2: %+v", len(events), events)
	}
	call := events[0]
	if call.Type != eventkeys.EventToolCall || call.ToolCall == nil {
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
	if done.Type != eventkeys.EventDone || done.Message == nil {
		t.Fatalf("event 1 = %+v, want done with message", done)
	}
	if done.Message.StopReason != transport.StopReasonToolUse {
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

	stream, err := newTestClient(server.URL).StreamResponses(context.Background(), &transport.Request{
		Model:    transport.Model{ID: "gpt-5"},
		Messages: []transport.Message{{Role: transport.RoleUser, Text: "hi"}},
	})
	if err != nil {
		t.Fatalf("StreamResponses error: %v", err)
	}
	events := collectEvents(t, stream)
	if len(events) != 2 || events[0].Type != eventkeys.EventToolCall || events[0].ToolCall == nil {
		t.Fatalf("events = %+v, want tool call then done", events)
	}
	if string(events[0].ToolCall.Arguments) != `{"code":"2"}` {
		t.Errorf("Arguments = %s, want {\"code\":\"2\"}", events[0].ToolCall.Arguments)
	}
	if events[1].Type != eventkeys.EventDone || events[1].Message == nil {
		t.Fatalf("event 1 = %+v, want done", events[1])
	}
	if events[1].Message.StopReason != transport.StopReasonToolUse {
		t.Errorf("StopReason = %q, want toolUse", events[1].Message.StopReason)
	}
}

func TestShouldMapLengthWhenResponsesStreamIsIncompleteWithMaxOutputTokens(t *testing.T) {
	server := sseServer(t, `event: response.incomplete
data: {"type":"response.incomplete","response":{"id":"resp_1","status":"incomplete","incomplete_details":{"reason":"max_output_tokens"},"usage":{"input_tokens":5,"output_tokens":10,"total_tokens":15}}}

`)
	defer server.Close()

	stream, err := newTestClient(server.URL).StreamResponses(context.Background(), &transport.Request{
		Model:    transport.Model{ID: "gpt-5"},
		Messages: []transport.Message{{Role: transport.RoleUser, Text: "hi"}},
	})
	if err != nil {
		t.Fatalf("StreamResponses error: %v", err)
	}
	events := collectEvents(t, stream)
	if len(events) != 1 {
		t.Fatalf("events = %d, want 1: %+v", len(events), events)
	}
	if events[0].Type != eventkeys.EventDone || events[0].Message == nil {
		t.Fatalf("event 0 = %+v, want done with message", events[0])
	}
	if events[0].Message.StopReason != transport.StopReasonLength {
		t.Errorf("StopReason = %q, want length", events[0].Message.StopReason)
	}
}

func TestShouldReportErrorWhenResponsesStreamIsIncompleteForContentFilter(t *testing.T) {
	server := sseServer(t, `event: response.incomplete
data: {"type":"response.incomplete","response":{"id":"resp_1","status":"incomplete","incomplete_details":{"reason":"content_filter"}}}

`)
	defer server.Close()

	stream, err := newTestClient(server.URL).StreamResponses(context.Background(), &transport.Request{
		Model:    transport.Model{ID: "gpt-5"},
		Messages: []transport.Message{{Role: transport.RoleUser, Text: "hi"}},
	})
	if err != nil {
		t.Fatalf("StreamResponses error: %v", err)
	}
	events := collectEvents(t, stream)
	if len(events) != 1 {
		t.Fatalf("events = %d, want 1: %+v", len(events), events)
	}
	if events[0].Type != eventkeys.EventError {
		t.Fatalf("event type = %q, want error", events[0].Type)
	}
	if events[0].Error != "response incomplete: content_filter" {
		t.Errorf("Error = %q, want response incomplete: content_filter", events[0].Error)
	}
	if events[0].Message == nil || events[0].Message.StopReason != transport.StopReasonError {
		t.Errorf("Message = %+v, want stop reason error", events[0].Message)
	}
}

func TestShouldReportErrorWhenResponsesStreamEmitsErrorEvent(t *testing.T) {
	server := sseServer(t, `event: error
data: {"type":"error","code":"server_error","message":"boom"}

`)
	defer server.Close()

	stream, err := newTestClient(server.URL).StreamResponses(context.Background(), &transport.Request{
		Model:    transport.Model{ID: "gpt-5"},
		Messages: []transport.Message{{Role: transport.RoleUser, Text: "hi"}},
	})
	if err != nil {
		t.Fatalf("StreamResponses error: %v", err)
	}
	events := collectEvents(t, stream)
	if len(events) != 1 || events[0].Type != eventkeys.EventError {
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

	stream, err := newTestClient(server.URL).StreamResponses(context.Background(), &transport.Request{
		Model:    transport.Model{ID: "gpt-5"},
		Messages: []transport.Message{{Role: transport.RoleUser, Text: "hi"}},
	})
	if err != nil {
		t.Fatalf("StreamResponses error: %v", err)
	}
	events := collectEvents(t, stream)
	if len(events) != 1 || events[0].Type != eventkeys.EventError {
		t.Fatalf("events = %+v, want one error event", events)
	}
	if events[0].Error != "overloaded: try later" {
		t.Errorf("Error = %q, want overloaded: try later", events[0].Error)
	}
}

func TestShouldReturnAPIErrorWhenResponsesServerRejectsRequest(t *testing.T) {
	server := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, "rate limited")
	}))
	defer server.Close()

	_, err := newTestClient(server.URL).StreamResponses(context.Background(), &transport.Request{
		Model:    transport.Model{ID: "gpt-5"},
		Messages: []transport.Message{{Role: transport.RoleUser, Text: "hi"}},
	})
	var apiErr *transport.APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("error = %v, want *transport.APIError", err)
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

	stream, err := newTestClient(server.URL).StreamResponses(context.Background(), &transport.Request{
		Model:    transport.Model{ID: "gpt-5"},
		Messages: []transport.Message{{Role: transport.RoleUser, Text: "hi"}},
	})
	if err != nil {
		t.Fatalf("StreamResponses error: %v", err)
	}
	defer func() { _ = stream.Close() }()
	ev, err := stream.Next()
	if err != nil || ev.Type != eventkeys.EventTextDelta {
		t.Fatalf("first Next = %+v, %v, want text delta", ev, err)
	}
	_, err = stream.Next()
	if !errors.Is(err, transport.ErrStreamIncomplete) {
		t.Errorf("second Next error = %v, want ErrStreamIncomplete", err)
	}
}

func TestShouldReturnMissingAPIKeyWhenResponsesClientHasNoAuth(t *testing.T) {
	client := New(transport.ClientConfig{BaseURL: "http://example.invalid"})
	_, err := client.StreamResponses(context.Background(), &transport.Request{
		Model:    transport.Model{ID: "gpt-5"},
		Messages: []transport.Message{{Role: transport.RoleUser, Text: "hi"}},
	})
	if !errors.Is(err, transport.ErrMissingAPIKey) {
		t.Errorf("error = %v, want ErrMissingAPIKey", err)
	}
}

func TestShouldReturnMissingBaseURLWhenResponsesBaseURLIsEmpty(t *testing.T) {
	client := New(transport.ClientConfig{APIKey: "sk-test"})
	_, err := client.StreamResponses(context.Background(), &transport.Request{
		Model:    transport.Model{ID: "gpt-5"},
		Messages: []transport.Message{{Role: transport.RoleUser, Text: "hi"}},
	})
	if !errors.Is(err, transport.ErrMissingBaseURL) {
		t.Errorf("error = %v, want ErrMissingBaseURL", err)
	}
}

func TestShouldMapCacheAndReasoningTokensWhenResponsesUsageHasSplits(t *testing.T) {
	server := sseServer(t, `event: response.output_text.delta
data: {"type":"response.output_text.delta","output_index":0,"delta":"Hi"}

event: response.completed
data: {"type":"response.completed","response":{"id":"resp_6","model":"gpt-5","status":"completed","usage":{"input_tokens":20,"output_tokens":9,"total_tokens":29,"input_tokens_details":{"cached_tokens":5,"cache_write_tokens":3},"output_tokens_details":{"reasoning_tokens":4}}}}

`)
	defer server.Close()

	stream, err := newTestClient(server.URL).StreamResponses(context.Background(), &transport.Request{
		Model:    transport.Model{ID: "gpt-5"},
		Messages: []transport.Message{{Role: transport.RoleUser, Text: "hi"}},
	})
	if err != nil {
		t.Fatalf("StreamResponses error: %v", err)
	}
	events := collectEvents(t, stream)
	done := events[len(events)-1]
	reasoning := 4
	wantUsage := transport.Usage{Input: 12, Output: 9, CacheRead: 5, CacheWrite: 3, Reasoning: &reasoning, TotalTokens: 29}
	if done.Message == nil || !reflect.DeepEqual(done.Message.Usage, wantUsage) {
		t.Errorf("Usage = %+v, want %+v", done.Message.Usage, wantUsage)
	}
}

func TestShouldAllowHeaderAuthWhenResponsesAPIKeyIsEmpty(t *testing.T) {
	gotAuth := make(chan string, 1)
	server := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth <- r.Header.Get("Authorization")
	}))
	defer server.Close()

	client := New(transport.ClientConfig{
		BaseURL:    server.URL.String(),
		Headers:    map[string]string{"Authorization": "Bearer header-token"},
		HTTPClient: server.HTTPClient,
	})
	stream, err := client.StreamResponses(context.Background(), &transport.Request{
		Model:    transport.Model{ID: "gpt-5"},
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
