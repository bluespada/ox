package app

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/bluespada/ox/internal/schema/transport"
)

const completionsToolCallSSE = `data: {"id":"chatcmpl-tool","model":"m","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"codemode","arguments":"{\"code\":\"1+1\",\"status\":\"math\"}"}}]}}]}

data: {"id":"chatcmpl-tool","model":"m","choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}

data: {"id":"chatcmpl-tool","model":"m","choices":[],"usage":{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15}}

data: [DONE]

`

const completionsTextAndToolCallSSE = `data: {"id":"chatcmpl-tool","model":"m","choices":[{"index":0,"delta":{"content":"calling","tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"codemode","arguments":"{\"code\":\"1\",\"status\":\"s\"}"}}]}}]}

data: {"id":"chatcmpl-tool","model":"m","choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}

data: [DONE]

`

func TestShouldRunCodemodeAndPersistToolExchangeWhenModelRequestsToolCall(t *testing.T) {
	server, log := newScriptedServer(t,
		scriptedResponse{body: completionsToolCallSSE},
		scriptedResponse{body: completionsSSE},
	)
	env := setupProvider(t, server.URL, "openai-completions")
	var out, errOut bytes.Buffer

	if err := runTest(env, server, Options{Prompt: "hi"}, strings.NewReader(""), &out, &errOut, nil); err != nil {
		t.Fatalf("run() error = %v", err)
	}
	if got, want := out.String(), "tool_call_start: codemode {\"code\":\"1+1\",\"status\":\"math\"}\ncodemode: {\"code\":\"1+1\",\"status\":\"math\"}\ntool_call_end: codemode 2\nhello\n"; got != want {
		t.Errorf("out = %q, want %q", got, want)
	}
	requests := log.all()
	if len(requests) != 2 {
		t.Fatalf("requests = %d, want 2", len(requests))
	}
	var body struct {
		Tools []struct {
			Type     string `json:"type"`
			Function struct {
				Name string `json:"name"`
			} `json:"function"`
		} `json:"tools"`
		Messages []struct {
			Role       string `json:"role"`
			Content    string `json:"content"`
			ToolCallID string `json:"tool_call_id"`
			ToolCalls  []struct {
				ID       string `json:"id"`
				Function struct {
					Name      string `json:"name"`
					Arguments string `json:"arguments"`
				} `json:"function"`
			} `json:"tool_calls"`
		} `json:"messages"`
	}
	decodeJSON(t, requests[1].body, &body)
	if len(body.Tools) != 1 || body.Tools[0].Type != "function" || body.Tools[0].Function.Name != "codemode" {
		t.Errorf("tools = %+v, want one function codemode", body.Tools)
	}
	if len(body.Messages) != 4 {
		t.Fatalf("follow-up messages = %d, want 4", len(body.Messages))
	}
	if body.Messages[0].Role != "system" {
		t.Errorf("message 0 = %+v, want system prompt", body.Messages[0])
	}
	if body.Messages[1].Role != "user" || body.Messages[1].Content != "hi" {
		t.Errorf("message 1 = %+v, want user hi", body.Messages[1])
	}
	if body.Messages[2].Role != "assistant" || len(body.Messages[2].ToolCalls) != 1 ||
		body.Messages[2].ToolCalls[0].ID != "call_1" || body.Messages[2].ToolCalls[0].Function.Name != "codemode" ||
		body.Messages[2].ToolCalls[0].Function.Arguments != `{"code":"1+1","status":"math"}` {
		t.Errorf("message 2 = %+v, want assistant call_1 codemode with args", body.Messages[2])
	}
	if body.Messages[3].Role != "tool" || body.Messages[3].ToolCallID != "call_1" || body.Messages[3].Content != "2" {
		t.Errorf("message 3 = %+v, want tool call_1 content 2", body.Messages[3])
	}

	transcript, entries := sessionState(t, env)
	wantTranscript := []transport.Message{
		{Role: transport.RoleUser, Text: "hi"},
		{
			Role: transport.RoleAssistant,
			ToolCalls: []transport.ToolCall{{
				ID:        "call_1",
				Name:      "codemode",
				Arguments: json.RawMessage(`{"code":"1+1","status":"math"}`),
			}},
		},
		{Role: transport.RoleTool, ToolCallID: "call_1", ToolName: "codemode", Text: "2"},
		{Role: transport.RoleAssistant, Text: "hello"},
	}
	if !reflect.DeepEqual(transcript, wantTranscript) {
		t.Errorf("transcript = %#v, want %#v", transcript, wantTranscript)
	}
	if len(entries) != 4 {
		t.Fatalf("entries = %d, want 4", len(entries))
	}
	if entries[1].Model != "m" || entries[1].StopReason != transport.StopReasonToolUse {
		t.Errorf("assistant tool entry meta = %q/%q, want m/toolUse", entries[1].Model, entries[1].StopReason)
	}
	if entries[1].Usage == nil || entries[1].Usage.TotalTokens != 15 {
		t.Errorf("assistant tool entry usage = %+v, want total 15", entries[1].Usage)
	}
	if entries[3].Model != "m" || entries[3].StopReason != transport.StopReasonStop {
		t.Errorf("final entry meta = %q/%q, want m/stop", entries[3].Model, entries[3].StopReason)
	}
	if entries[3].Usage == nil || entries[3].Usage.TotalTokens != 6 {
		t.Errorf("final entry usage = %+v, want total 6", entries[3].Usage)
	}
}

func TestShouldPrintNewlineBetweenRoundsWhenToolCallRoundHasText(t *testing.T) {
	server, _ := newScriptedServer(t,
		scriptedResponse{body: completionsTextAndToolCallSSE},
		scriptedResponse{body: completionsSSE},
	)
	env := setupProvider(t, server.URL, "openai-completions")
	var out, errOut bytes.Buffer

	if err := runTest(env, server, Options{Prompt: "hi"}, strings.NewReader(""), &out, &errOut, nil); err != nil {
		t.Fatalf("run() error = %v", err)
	}
	if got, want := out.String(), "calling\ntool_call_start: codemode {\"code\":\"1\",\"status\":\"s\"}\ncodemode: {\"code\":\"1\",\"status\":\"s\"}\ntool_call_end: codemode 1\nhello\n"; got != want {
		t.Errorf("out = %q, want %q", got, want)
	}
}

func TestShouldAdvertiseCodemodeSchemaWhenToolsEnabled(t *testing.T) {
	server, log := newScriptedServer(t, scriptedResponse{body: completionsToolCallSSE}, scriptedResponse{body: completionsSSE})
	env := setupProvider(t, server.URL, "openai-completions")
	var out, errOut bytes.Buffer

	if err := runTest(env, server, Options{Prompt: "hi"}, strings.NewReader(""), &out, &errOut, nil); err != nil {
		t.Fatalf("run() error = %v", err)
	}
	var body struct {
		Tools []struct {
			Function struct {
				Parameters struct {
					Required []string `json:"required"`
				} `json:"parameters"`
			} `json:"function"`
		} `json:"tools"`
	}
	decodeJSON(t, log.all()[0].body, &body)
	if len(body.Tools) != 1 || !reflect.DeepEqual(body.Tools[0].Function.Parameters.Required, []string{"code", "status"}) {
		t.Errorf("tool required fields = %+v, want [code status]", body.Tools)
	}
}

func TestShouldKeepCodemodeOnSurfaceWhenNoToolsFlagSet(t *testing.T) {
	server, log := newScriptedServer(t, scriptedResponse{body: completionsToolCallSSE}, scriptedResponse{body: completionsSSE})
	env := setupProvider(t, server.URL, "openai-completions")
	var out, errOut bytes.Buffer

	if err := runTest(env, server, Options{NoTools: true, Prompt: "hi"}, strings.NewReader(""), &out, &errOut, nil); err != nil {
		t.Fatalf("run() error = %v", err)
	}
	requests := log.all()
	if len(requests) != 2 {
		t.Fatalf("requests = %d, want 2", len(requests))
	}
	var body struct {
		Tools []struct {
			Function struct {
				Name string `json:"name"`
			} `json:"function"`
		} `json:"tools"`
	}
	decodeJSON(t, requests[0].body, &body)
	if len(body.Tools) != 1 || body.Tools[0].Function.Name != "codemode" {
		t.Fatalf("request tools = %+v, want one codemode tool", body.Tools)
	}
	if got, want := out.String(), "tool_call_start: codemode {\"code\":\"1+1\",\"status\":\"math\"}\ncodemode: {\"code\":\"1+1\",\"status\":\"math\"}\ntool_call_end: codemode 2\nhello\n"; got != want {
		t.Errorf("out = %q, want %q", got, want)
	}
	transcript, _ := sessionState(t, env)
	wantTool := transport.Message{Role: transport.RoleTool, ToolCallID: "call_1", ToolName: "codemode", Text: "2"}
	if len(transcript) != 4 || !reflect.DeepEqual(transcript[2], wantTool) {
		t.Errorf("transcript = %#v, want tool message %#v", transcript, wantTool)
	}
}

func TestShouldKeepToolExchangeAcrossTurnsWhenNoSessionSet(t *testing.T) {
	server, log := newScriptedServer(t,
		scriptedResponse{body: completionsToolCallSSE},
		scriptedResponse{body: completionsSSE},
		scriptedResponse{body: completionsSSE},
	)
	env := setupProvider(t, server.URL, "openai-completions")
	var out, errOut bytes.Buffer

	err := runTest(env, server, Options{NoSession: true}, strings.NewReader("first\nsecond\n"), &out, &errOut, newFakeWatcher())
	if err != nil {
		t.Fatalf("run() error = %v", err)
	}
	if got, want := out.String(), "tool_call_start: codemode {\"code\":\"1+1\",\"status\":\"math\"}\ncodemode: {\"code\":\"1+1\",\"status\":\"math\"}\ntool_call_end: codemode 2\nhello\nhello\n"; got != want {
		t.Errorf("out = %q, want %q", got, want)
	}
	requests := log.all()
	if len(requests) != 3 {
		t.Fatalf("requests = %d, want 3", len(requests))
	}
	var body struct {
		Messages []struct {
			Role       string `json:"role"`
			Content    string `json:"content"`
			ToolCallID string `json:"tool_call_id"`
			ToolCalls  []struct {
				ID string `json:"id"`
			} `json:"tool_calls"`
		} `json:"messages"`
	}
	decodeJSON(t, requests[2].body, &body)
	if len(body.Messages) != 6 {
		t.Fatalf("second turn messages = %d, want 6", len(body.Messages))
	}
	if body.Messages[0].Role != "system" {
		t.Errorf("message 0 = %+v, want system prompt", body.Messages[0])
	}
	if body.Messages[1].Role != "user" || body.Messages[1].Content != "first" {
		t.Errorf("message 1 = %+v, want user first", body.Messages[1])
	}
	if body.Messages[2].Role != "assistant" || len(body.Messages[2].ToolCalls) != 1 || body.Messages[2].ToolCalls[0].ID != "call_1" {
		t.Errorf("message 2 = %+v, want assistant call_1", body.Messages[2])
	}
	if body.Messages[3].Role != "tool" || body.Messages[3].ToolCallID != "call_1" || body.Messages[3].Content != "2" {
		t.Errorf("message 3 = %+v, want tool call_1 2", body.Messages[3])
	}
	if body.Messages[4].Role != "assistant" || body.Messages[4].Content != "hello" {
		t.Errorf("message 4 = %+v, want assistant hello", body.Messages[4])
	}
	if body.Messages[5].Role != "user" || body.Messages[5].Content != "second" {
		t.Errorf("message 5 = %+v, want user second", body.Messages[5])
	}
}
