package anthropiccompat

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"testing"

	"github.com/bluespada/ox/internal/protocol"
)

func TestShouldEncodeMessagesRequestWhenConversationHasToolCall(t *testing.T) {
	var gotBody []byte
	server := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %q, want POST", r.Method)
		}
		if r.URL.Path != "/api/v1/messages" {
			t.Errorf("path = %q, want /api/v1/messages", r.URL.Path)
		}
		if got := r.Header.Get("X-Api-Key"); got != "sk-ant" {
			t.Errorf("X-Api-Key = %q, want sk-ant", got)
		}
		if got := r.Header.Get("Anthropic-Version"); got != "2023-06-01" {
			t.Errorf("Anthropic-Version = %q, want 2023-06-01", got)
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

	client := New(protocol.ClientConfig{
		BaseURL:    server.URL.withPath("/api/v1").String(),
		APIKey:     "sk-ant",
		Headers:    map[string]string{"X-Custom": "custom-value"},
		HTTPClient: server.HTTPClient,
	})
	req := &protocol.Request{
		Model:  protocol.Model{ID: "claude-x", Reasoning: true, MaxOutput: 8000},
		System: "sys",
		Messages: []protocol.Message{
			{Role: protocol.RoleUser, Text: "hi"},
			{
				Role:               protocol.RoleAssistant,
				Reasoning:          "idea",
				ReasoningSignature: "sig",
				Text:               "calling",
				ToolCalls:          []protocol.ToolCall{{ID: "toolu_1", Name: "codemode", Arguments: json.RawMessage(`{"code":"1"}`)}},
			},
			{Role: protocol.RoleTool, ToolCallID: "toolu_1", ToolName: "codemode", Text: "ok"},
			{Role: protocol.RoleTool, ToolCallID: "toolu_2", ToolName: "codemode", Text: "bad", IsError: true},
		},
		Tools: []protocol.ToolDefinition{{
			Name:        "codemode",
			Description: "run js",
			Parameters:  json.RawMessage(`{"type":"object","properties":{"code":{"type":"string"}}}`),
		}},
		Effort: "medium",
	}
	stream, err := client.StreamMessages(context.Background(), req)
	if err != nil {
		t.Fatalf("StreamMessages error: %v", err)
	}
	_ = stream.Close()

	assertJSONEqual(t, gotBody, `{
		"model": "claude-x",
		"max_tokens": 8000,
		"system": [{"type": "text", "text": "sys"}],
		"messages": [
			{"role": "user", "content": [{"type": "text", "text": "hi"}]},
			{"role": "assistant", "content": [
				{"type": "thinking", "thinking": "idea", "signature": "sig"},
				{"type": "text", "text": "calling"},
				{"type": "tool_use", "id": "toolu_1", "name": "codemode", "input": {"code": "1"}}
			]},
			{"role": "user", "content": [
				{"type": "tool_result", "tool_use_id": "toolu_1", "content": [{"type": "text", "text": "ok"}], "is_error": false},
				{"type": "tool_result", "tool_use_id": "toolu_2", "content": [{"type": "text", "text": "bad"}], "is_error": true}
			]}
		],
		"tools": [{
			"name": "codemode",
			"description": "run js",
			"input_schema": {"type": "object", "properties": {"code": {"type": "string"}}}
		}],
		"thinking": {"type": "adaptive"},
		"output_config": {"effort": "medium"},
		"stream": true
	}`)
}

func TestShouldOmitReasoningAndUseDefaultMaxTokensWhenMessagesModelIsNotReasoning(t *testing.T) {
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

	temperature := 0.5
	stream, err := newTestClient(server.URL).StreamMessages(context.Background(), &protocol.Request{
		Model:       protocol.Model{ID: "claude-x"},
		Messages:    []protocol.Message{{Role: protocol.RoleUser, Text: "hi"}},
		Effort:      "high",
		Temperature: &temperature,
	})
	if err != nil {
		t.Fatalf("StreamMessages error: %v", err)
	}
	_ = stream.Close()

	assertJSONEqual(t, gotBody, `{
		"model": "claude-x",
		"max_tokens": 16384,
		"messages": [{"role": "user", "content": [{"type": "text", "text": "hi"}]}],
		"temperature": 0.5,
		"stream": true
	}`)
}

func TestShouldStreamTextAndReasoningWhenMessagesServerSendsBlocks(t *testing.T) {
	server := sseServer(t, `event: message_start
data: {"type":"message_start","message":{"id":"msg_1","model":"claude-x","usage":{"input_tokens":25,"output_tokens":1,"cache_read_input_tokens":5,"cache_creation_input_tokens":2}}}

event: content_block_start
data: {"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":"","signature":""}}

event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"Hmm"}}

event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"sig-1"}}

event: content_block_stop
data: {"type":"content_block_stop","index":0}

event: content_block_start
data: {"type":"content_block_start","index":1,"content_block":{"type":"text","text":""}}

event: content_block_delta
data: {"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"Hi"}}

event: content_block_delta
data: {"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"!"}}

event: content_block_stop
data: {"type":"content_block_stop","index":1}

event: message_delta
data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":7}}

event: message_stop
data: {"type":"message_stop"}

`)
	defer server.Close()

	stream, err := newTestClient(server.URL).StreamMessages(context.Background(), &protocol.Request{
		Model:    protocol.Model{ID: "claude-x", Reasoning: true},
		Messages: []protocol.Message{{Role: protocol.RoleUser, Text: "hi"}},
		Effort:   "high",
	})
	if err != nil {
		t.Fatalf("StreamMessages error: %v", err)
	}
	events := collectEvents(t, stream)
	if len(events) != 4 {
		t.Fatalf("events = %d, want 4: %+v", len(events), events)
	}
	if events[0].Type != protocol.EventReasoningDelta || events[0].Delta != "Hmm" {
		t.Errorf("event 0 = %+v, want reasoning delta Hmm", events[0])
	}
	if events[1].Type != protocol.EventTextDelta || events[1].Delta != "Hi" {
		t.Errorf("event 1 = %+v, want text delta Hi", events[1])
	}
	if events[2].Type != protocol.EventTextDelta || events[2].Delta != "!" {
		t.Errorf("event 2 = %+v, want text delta !", events[2])
	}
	done := events[3]
	if done.Type != protocol.EventDone || done.Message == nil {
		t.Fatalf("event 3 = %+v, want done with message", done)
	}
	msg := done.Message
	if msg.ID != "msg_1" || msg.Model != "claude-x" {
		t.Errorf("message id/model = %q/%q, want msg_1/claude-x", msg.ID, msg.Model)
	}
	if msg.Reasoning != "Hmm" || msg.ReasoningSignature != "sig-1" {
		t.Errorf("Reasoning/Signature = %q/%q, want Hmm/sig-1", msg.Reasoning, msg.ReasoningSignature)
	}
	if msg.Text != "Hi!" {
		t.Errorf("Text = %q, want Hi!", msg.Text)
	}
	if msg.StopReason != protocol.StopReasonStop {
		t.Errorf("StopReason = %q, want stop", msg.StopReason)
	}
	wantUsage := protocol.Usage{Input: 25, Output: 7, CacheRead: 5, CacheWrite: 2, TotalTokens: 39}
	if !reflect.DeepEqual(msg.Usage, wantUsage) {
		t.Errorf("Usage = %+v, want %+v", msg.Usage, wantUsage)
	}
}

func TestShouldEmitToolCallWhenMessagesStreamCompletesToolUse(t *testing.T) {
	server := sseServer(t, `event: message_start
data: {"type":"message_start","message":{"id":"msg_2","model":"claude-x","usage":{"input_tokens":10,"output_tokens":1}}}

event: content_block_start
data: {"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"toolu_1","name":"codemode","input":{}}}

event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{\"code\":"}}

event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"\"1\"}"}}

event: content_block_stop
data: {"type":"content_block_stop","index":0}

event: message_delta
data: {"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":5}}

event: message_stop
data: {"type":"message_stop"}

`)
	defer server.Close()

	stream, err := newTestClient(server.URL).StreamMessages(context.Background(), &protocol.Request{
		Model:    protocol.Model{ID: "claude-x"},
		Messages: []protocol.Message{{Role: protocol.RoleUser, Text: "hi"}},
	})
	if err != nil {
		t.Fatalf("StreamMessages error: %v", err)
	}
	events := collectEvents(t, stream)
	if len(events) != 2 {
		t.Fatalf("events = %d, want 2: %+v", len(events), events)
	}
	call := events[0]
	if call.Type != protocol.EventToolCall || call.ToolCall == nil {
		t.Fatalf("event 0 = %+v, want tool call", call)
	}
	if call.ToolCall.ID != "toolu_1" || call.ToolCall.Name != "codemode" {
		t.Errorf("ToolCall id/name = %q/%q, want toolu_1/codemode", call.ToolCall.ID, call.ToolCall.Name)
	}
	if string(call.ToolCall.Arguments) != `{"code":"1"}` {
		t.Errorf("Arguments = %s, want {\"code\":\"1\"}", call.ToolCall.Arguments)
	}
	if call.ToolCall.ArgumentsError != "" {
		t.Errorf("ArgumentsError = %q, want empty", call.ToolCall.ArgumentsError)
	}
	done := events[1]
	if done.Type != protocol.EventDone || done.Message == nil {
		t.Fatalf("event 1 = %+v, want done with message", done)
	}
	if done.Message.StopReason != protocol.StopReasonToolUse {
		t.Errorf("StopReason = %q, want toolUse", done.Message.StopReason)
	}
	if len(done.Message.ToolCalls) != 1 || string(done.Message.ToolCalls[0].Arguments) != `{"code":"1"}` {
		t.Errorf("ToolCalls = %+v, want one call with arguments {\"code\":\"1\"}", done.Message.ToolCalls)
	}
}

func TestShouldEmitRedactedReasoningWhenMessagesServerSendsRedactedReasoningBlock(t *testing.T) {
	server := sseServer(t, `event: message_start
data: {"type":"message_start","message":{"id":"msg_3","model":"claude-x","usage":{"input_tokens":5,"output_tokens":1}}}

event: content_block_start
data: {"type":"content_block_start","index":0,"content_block":{"type":"redacted_thinking","data":"opaque-data"}}

event: content_block_stop
data: {"type":"content_block_stop","index":0}

event: message_delta
data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":2}}

event: message_stop
data: {"type":"message_stop"}

`)
	defer server.Close()

	stream, err := newTestClient(server.URL).StreamMessages(context.Background(), &protocol.Request{
		Model:    protocol.Model{ID: "claude-x"},
		Messages: []protocol.Message{{Role: protocol.RoleUser, Text: "hi"}},
	})
	if err != nil {
		t.Fatalf("StreamMessages error: %v", err)
	}
	events := collectEvents(t, stream)
	if len(events) != 1 || events[0].Type != protocol.EventDone || events[0].Message == nil {
		t.Fatalf("events = %+v, want one done event", events)
	}
	msg := events[0].Message
	if !msg.ReasoningRedacted {
		t.Errorf("ReasoningRedacted = false, want true")
	}
	if msg.ReasoningSignature != "opaque-data" {
		t.Errorf("ReasoningSignature = %q, want opaque-data", msg.ReasoningSignature)
	}
	if msg.Reasoning != "[Reasoning redacted]" {
		t.Errorf("Reasoning = %q, want [Reasoning redacted]", msg.Reasoning)
	}
}

func TestShouldReportErrorWhenMessagesServerSendsErrorEvent(t *testing.T) {
	server := sseServer(t, `event: error
data: {"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}

`)
	defer server.Close()

	stream, err := newTestClient(server.URL).StreamMessages(context.Background(), &protocol.Request{
		Model:    protocol.Model{ID: "claude-x"},
		Messages: []protocol.Message{{Role: protocol.RoleUser, Text: "hi"}},
	})
	if err != nil {
		t.Fatalf("StreamMessages error: %v", err)
	}
	events := collectEvents(t, stream)
	if len(events) != 1 || events[0].Type != protocol.EventError {
		t.Fatalf("events = %+v, want one error event", events)
	}
	if events[0].Error != "Overloaded" {
		t.Errorf("Error = %q, want Overloaded", events[0].Error)
	}
	if events[0].Message == nil || events[0].Message.StopReason != protocol.StopReasonError {
		t.Errorf("Message = %+v, want stop reason error", events[0].Message)
	}
}

func TestShouldReturnAPIErrorWhenMessagesServerRejectsRequest(t *testing.T) {
	server := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, "invalid key")
	}))
	defer server.Close()

	_, err := newTestClient(server.URL).StreamMessages(context.Background(), &protocol.Request{
		Model:    protocol.Model{ID: "claude-x"},
		Messages: []protocol.Message{{Role: protocol.RoleUser, Text: "hi"}},
	})
	var apiErr *protocol.APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("error = %v, want *transport.APIError", err)
	}
	if apiErr.StatusCode != http.StatusUnauthorized || apiErr.Body != "invalid key" {
		t.Errorf("APIError = %+v, want 401 invalid key", *apiErr)
	}
}

func TestShouldReturnStreamIncompleteWhenMessagesStreamEndsWithoutMessageStop(t *testing.T) {
	server := sseServer(t, `event: message_start
data: {"type":"message_start","message":{"id":"msg_4","model":"claude-x","usage":{"input_tokens":5,"output_tokens":1}}}

`)
	defer server.Close()

	stream, err := newTestClient(server.URL).StreamMessages(context.Background(), &protocol.Request{
		Model:    protocol.Model{ID: "claude-x"},
		Messages: []protocol.Message{{Role: protocol.RoleUser, Text: "hi"}},
	})
	if err != nil {
		t.Fatalf("StreamMessages error: %v", err)
	}
	defer func() { _ = stream.Close() }()
	for {
		_, err = stream.Next()
		if err != nil {
			break
		}
	}
	if !errors.Is(err, protocol.ErrStreamIncomplete) {
		t.Errorf("Next error = %v, want ErrStreamIncomplete", err)
	}
}

func TestShouldReturnMissingAPIKeyWhenMessagesClientHasNoAuth(t *testing.T) {
	client := New(protocol.ClientConfig{BaseURL: "http://example.invalid"})
	_, err := client.StreamMessages(context.Background(), &protocol.Request{
		Model:    protocol.Model{ID: "claude-x"},
		Messages: []protocol.Message{{Role: protocol.RoleUser, Text: "hi"}},
	})
	if !errors.Is(err, protocol.ErrMissingAPIKey) {
		t.Errorf("error = %v, want ErrMissingAPIKey", err)
	}
}

func TestShouldReturnMissingBaseURLWhenMessagesBaseURLIsEmpty(t *testing.T) {
	client := New(protocol.ClientConfig{APIKey: "sk-ant"})
	_, err := client.StreamMessages(context.Background(), &protocol.Request{
		Model:    protocol.Model{ID: "claude-x"},
		Messages: []protocol.Message{{Role: protocol.RoleUser, Text: "hi"}},
	})
	if !errors.Is(err, protocol.ErrMissingBaseURL) {
		t.Errorf("error = %v, want ErrMissingBaseURL", err)
	}
}

func TestShouldAllowHeaderAuthWhenMessagesAPIKeyIsEmpty(t *testing.T) {
	gotAuth := make(chan string, 1)
	server := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth <- r.Header.Get("Authorization")
	}))
	defer server.Close()

	client := New(protocol.ClientConfig{
		BaseURL:    server.URL.String(),
		Headers:    map[string]string{"Authorization": "Bearer header-token"},
		HTTPClient: server.HTTPClient,
	})
	stream, err := client.StreamMessages(context.Background(), &protocol.Request{
		Model:    protocol.Model{ID: "claude-x"},
		Messages: []protocol.Message{{Role: protocol.RoleUser, Text: "hi"}},
	})
	if err != nil {
		t.Fatalf("StreamMessages error: %v", err)
	}
	_ = stream.Close()
	if got := <-gotAuth; got != "Bearer header-token" {
		t.Errorf("Authorization = %q, want Bearer header-token", got)
	}
}

func TestShouldMapLengthWhenMessagesStopReasonIsMaxTokens(t *testing.T) {
	server := sseServer(t, `event: message_start
data: {"type":"message_start","message":{"id":"msg_5","model":"claude-x","usage":{"input_tokens":4,"output_tokens":1}}}

event: message_delta
data: {"type":"message_delta","delta":{"stop_reason":"max_tokens"},"usage":{"output_tokens":3}}

event: message_stop
data: {"type":"message_stop"}

`)
	defer server.Close()

	stream, err := newTestClient(server.URL).StreamMessages(context.Background(), &protocol.Request{
		Model:    protocol.Model{ID: "claude-x"},
		Messages: []protocol.Message{{Role: protocol.RoleUser, Text: "hi"}},
	})
	if err != nil {
		t.Fatalf("StreamMessages error: %v", err)
	}
	events := collectEvents(t, stream)
	if len(events) != 1 || events[0].Type != protocol.EventDone || events[0].Message == nil {
		t.Fatalf("events = %+v, want one done event", events)
	}
	if events[0].Message.StopReason != protocol.StopReasonLength {
		t.Errorf("StopReason = %q, want length", events[0].Message.StopReason)
	}
}

func TestShouldReportErrorWhenMessagesStopReasonIsUnsupported(t *testing.T) {
	server := sseServer(t, `event: message_start
data: {"type":"message_start","message":{"id":"msg_6","model":"claude-x","usage":{"input_tokens":4,"output_tokens":1}}}

event: message_delta
data: {"type":"message_delta","delta":{"stop_reason":"refusal"},"usage":{"output_tokens":3}}

event: message_stop
data: {"type":"message_stop"}

`)
	defer server.Close()

	stream, err := newTestClient(server.URL).StreamMessages(context.Background(), &protocol.Request{
		Model:    protocol.Model{ID: "claude-x"},
		Messages: []protocol.Message{{Role: protocol.RoleUser, Text: "hi"}},
	})
	if err != nil {
		t.Fatalf("StreamMessages error: %v", err)
	}
	events := collectEvents(t, stream)
	if len(events) != 1 || events[0].Type != protocol.EventError {
		t.Fatalf("events = %+v, want one error event", events)
	}
	if events[0].Error != "unsupported stop reason: refusal" {
		t.Errorf("Error = %q, want unsupported stop reason: refusal", events[0].Error)
	}
	if events[0].Message == nil || events[0].Message.StopReason != protocol.StopReasonError {
		t.Errorf("Message = %+v, want stop reason error", events[0].Message)
	}
}

func TestShouldReportArgumentsErrorWhenMessagesToolInputIsInvalidJSON(t *testing.T) {
	server := sseServer(t, `event: message_start
data: {"type":"message_start","message":{"id":"msg_7","model":"claude-x","usage":{"input_tokens":4,"output_tokens":1}}}

event: content_block_start
data: {"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"toolu_9","name":"codemode","input":{}}}

event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"not json"}}

event: content_block_stop
data: {"type":"content_block_stop","index":0}

event: message_delta
data: {"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":3}}

event: message_stop
data: {"type":"message_stop"}

`)
	defer server.Close()

	stream, err := newTestClient(server.URL).StreamMessages(context.Background(), &protocol.Request{
		Model:    protocol.Model{ID: "claude-x"},
		Messages: []protocol.Message{{Role: protocol.RoleUser, Text: "hi"}},
	})
	if err != nil {
		t.Fatalf("StreamMessages error: %v", err)
	}
	events := collectEvents(t, stream)
	if len(events) != 2 || events[0].Type != protocol.EventToolCall || events[0].ToolCall == nil {
		t.Fatalf("events = %+v, want tool call then done", events)
	}
	if string(events[0].ToolCall.Arguments) != `{}` {
		t.Errorf("Arguments = %s, want {}", events[0].ToolCall.Arguments)
	}
	if events[0].ToolCall.ArgumentsError != "invalid tool call arguments: not json" {
		t.Errorf("ArgumentsError = %q, want invalid tool call arguments: not json", events[0].ToolCall.ArgumentsError)
	}
}

func TestShouldMapCacheWrite1hAndReasoningWhenMessagesUsageHasSplits(t *testing.T) {
	server := sseServer(t, `event: message_start
data: {"type":"message_start","message":{"id":"msg_8","model":"claude-x","usage":{"input_tokens":25,"output_tokens":1,"cache_read_input_tokens":5,"cache_creation_input_tokens":2,"cache_creation":{"ephemeral_1h_input_tokens":1},"output_tokens_details":{"thinking_tokens":3}}}}

event: content_block_start
data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}

event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Hi"}}

event: content_block_stop
data: {"type":"content_block_stop","index":0}

event: message_delta
data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":7,"output_tokens_details":{"thinking_tokens":6}}}

event: message_stop
data: {"type":"message_stop"}

`)
	defer server.Close()

	stream, err := newTestClient(server.URL).StreamMessages(context.Background(), &protocol.Request{
		Model:    protocol.Model{ID: "claude-x", Reasoning: true},
		Messages: []protocol.Message{{Role: protocol.RoleUser, Text: "hi"}},
		Effort:   "high",
	})
	if err != nil {
		t.Fatalf("StreamMessages error: %v", err)
	}
	events := collectEvents(t, stream)
	done := events[len(events)-1]
	cacheWrite1h := 1
	reasoning := 6
	wantUsage := protocol.Usage{
		Input:        25,
		Output:       7,
		CacheRead:    5,
		CacheWrite:   2,
		CacheWrite1h: &cacheWrite1h,
		Reasoning:    &reasoning,
		TotalTokens:  39,
	}
	if done.Message == nil || !reflect.DeepEqual(done.Message.Usage, wantUsage) {
		t.Errorf("Usage = %+v, want %+v", done.Message.Usage, wantUsage)
	}
}

func TestShouldStripV1SuffixWhenBuildingSDKBaseURL(t *testing.T) {
	if got := sdkBaseURL("https://example.test/api/v1"); got != "https://example.test/api" {
		t.Errorf("sdkBaseURL = %q, want https://example.test/api", got)
	}
}

func TestShouldKeepBaseURLWhenBuildingSDKBaseURLWithoutV1(t *testing.T) {
	if got := sdkBaseURL("https://example.test/"); got != "https://example.test" {
		t.Errorf("sdkBaseURL = %q, want https://example.test", got)
	}
}

func TestShouldEmitLiveUsageWhenMessagesStreamReportsTokens(t *testing.T) {
	server := sseServer(t, `event: message_start
data: {"type":"message_start","message":{"id":"msg_1","model":"claude-x","usage":{"input_tokens":25,"output_tokens":1}}}

event: content_block_start
data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}

event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Hi"}}

event: content_block_stop
data: {"type":"content_block_stop","index":0}

event: message_delta
data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":7}}

event: message_stop
data: {"type":"message_stop"}

`)
	defer server.Close()

	stream, err := newTestClient(server.URL).StreamMessages(context.Background(), &protocol.Request{
		Model:    protocol.Model{ID: "claude-x"},
		Messages: []protocol.Message{{Role: protocol.RoleUser, Text: "hi"}},
	})
	if err != nil {
		t.Fatalf("StreamMessages error: %v", err)
	}
	defer func() { _ = stream.Close() }()
	var usages []protocol.Usage
	for {
		ev, err := stream.Next()
		if err != nil {
			break
		}
		if ev.Type == protocol.EventUsage && ev.Usage != nil {
			usages = append(usages, *ev.Usage)
		}
	}
	if len(usages) < 2 {
		t.Fatalf("usage events = %+v, want an early input usage and an updated output usage", usages)
	}
	if usages[0].Input != 25 {
		t.Fatalf("first usage = %+v, want input 25 from message_start", usages[0])
	}
	if last := usages[len(usages)-1]; last.Input != 25 || last.Output != 7 {
		t.Fatalf("last usage = %+v, want input 25 and output 7", last)
	}
}
