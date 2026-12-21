package app

import (
	"bytes"
	"errors"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/bluespada/ox/internal/schema/transport"
)

const completionsInvalidToolCallSSE = `data: {"id":"chatcmpl-tool","model":"m","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"codemode","arguments":"{\"code\":\"1\"}"}}]}}]}

data: {"id":"chatcmpl-tool","model":"m","choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}

data: [DONE]

`

func TestShouldPersistCompletedStepsWhenFollowUpRequestRejectsAfterToolCall(t *testing.T) {
	server, _ := newScriptedServer(t,
		scriptedResponse{body: completionsToolCallSSE},
		scriptedResponse{status: http.StatusInternalServerError, body: `{"error":{"message":"boom"}}`},
	)
	env := setupProvider(t, server.URL, "openai-completions")
	var out, errOut bytes.Buffer

	err := runTest(env, server, Options{Prompt: "hi"}, strings.NewReader(""), &out, &errOut, nil)
	var apiErr *transport.APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusInternalServerError {
		t.Fatalf("run() error = %v, want *transport.APIError with status 500", err)
	}
	if got, want := out.String(), "tool_call_start: codemode {\"code\":\"1+1\",\"status\":\"math\"}\ncodemode: {\"code\":\"1+1\",\"status\":\"math\"}\ntool_call_end: codemode 2\n"; got != want {
		t.Errorf("out = %q, want %q", got, want)
	}
	transcript, entries := sessionState(t, env)
	if len(transcript) != 3 || len(entries) != 3 {
		t.Errorf("session transcript/entries = %d/%d, want 3/3", len(transcript), len(entries))
	}
	if files := sessionFilePaths(t, env); len(files) != 1 {
		t.Errorf("session files = %v, want one session file", files)
	}
}

func TestShouldSendToolErrorResultWhenCodemodeArgumentsInvalid(t *testing.T) {
	server, log := newScriptedServer(t,
		scriptedResponse{body: completionsInvalidToolCallSSE},
		scriptedResponse{body: completionsSSE},
	)
	env := setupProvider(t, server.URL, "openai-completions")
	var out, errOut bytes.Buffer

	if err := runTest(env, server, Options{Prompt: "hi"}, strings.NewReader(""), &out, &errOut, nil); err != nil {
		t.Fatalf("run() error = %v", err)
	}
	if got, want := out.String(), "tool_call_start: codemode {\"code\":\"1\"}\ncodemode: {\"code\":\"1\"}\ntool_call_end: codemode error: runtime: invalid tool arguments: status is required\nhello\n"; got != want {
		t.Errorf("out = %q, want %q", got, want)
	}
	var body struct {
		Messages []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
	}
	requests := log.all()
	if len(requests) != 2 {
		t.Fatalf("requests = %d, want 2", len(requests))
	}
	decodeJSON(t, requests[1].body, &body)
	if len(body.Messages) != 4 || body.Messages[3].Role != "tool" ||
		body.Messages[3].Content != "runtime: invalid tool arguments: status is required" {
		t.Fatalf("follow-up messages = %+v, want tool result runtime: invalid tool arguments: status is required", body.Messages)
	}
	transcript, _ := sessionState(t, env)
	wantTool := transport.Message{
		Role:       transport.RoleTool,
		ToolCallID: "call_1",
		ToolName:   "codemode",
		Text:       "runtime: invalid tool arguments: status is required",
		IsError:    true,
	}
	if len(transcript) != 4 || !reflect.DeepEqual(transcript[2], wantTool) {
		t.Errorf("transcript = %#v, want tool message %#v", transcript, wantTool)
	}
}
