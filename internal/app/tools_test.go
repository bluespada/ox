package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func codemodeToolCallSSE(t *testing.T, code string) string {
	t.Helper()
	arguments, err := json.Marshal(map[string]string{"code": code, "status": "test"})
	if err != nil {
		t.Fatalf("Marshal() error = %v", err)
	}
	encodedArguments, err := json.Marshal(string(arguments))
	if err != nil {
		t.Fatalf("Marshal() error = %v", err)
	}
	return fmt.Sprintf(`data: {"id":"chatcmpl-tool","model":"m","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"codemode","arguments":%s}}]}}]}

data: {"id":"chatcmpl-tool","model":"m","choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}

data: [DONE]

`, encodedArguments)
}

func TestShouldAdvertiseToolFunctionsWhenBuildingSystemPrompt(t *testing.T) {
	server, log := newScriptedServer(t, scriptedResponse{body: completionsSSE})
	env := setupProvider(t, server.URL, "openai-completions")
	var out, errOut bytes.Buffer

	if err := runTest(env, server, Options{Prompt: "hi"}, strings.NewReader(""), &out, &errOut, nil); err != nil {
		t.Fatalf("run() error = %v", err)
	}
	var body struct {
		Messages []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
	}
	decodeJSON(t, log.all()[0].body, &body)
	if len(body.Messages) != 2 {
		t.Fatalf("messages = %+v, want system and user", body.Messages)
	}
	system := body.Messages[0].Content
	wantLine := `<available-function-call name="tools_search" call="tools_search(query: string, limit?: number): Promise<Array<{ name: string; description?: string; call: string; example?: string }>>">`
	if !strings.Contains(system, wantLine) {
		t.Errorf("system prompt missing %q:\n%s", wantLine, system)
	}
	for _, hidden := range []string{`name="shell"`, `name="read"`, `name="write"`, `name="edit"`, `name="skills_search"`} {
		if strings.Contains(system, hidden) {
			t.Errorf("system prompt should not list %s:\n%s", hidden, system)
		}
	}
}

func TestShouldCallReadToolFromCodemodeWhenModelRequestsIt(t *testing.T) {
	server, _ := newScriptedServer(t,
		scriptedResponse{body: codemodeToolCallSSE(t, `await read("note.txt")`)},
		scriptedResponse{body: completionsSSE},
	)
	env := setupProvider(t, server.URL, "openai-completions")
	writeFile(t, filepath.Join(env.cwd, "note.txt"), "alpha\nbeta\n")
	var out, errOut bytes.Buffer

	if err := runTest(env, server, Options{Prompt: "hi"}, strings.NewReader(""), &out, &errOut, nil); err != nil {
		t.Fatalf("run() error = %v", err)
	}
	if !strings.Contains(out.String(), "tool_call_end: codemode alpha\nbeta") {
		t.Errorf("out = %q, want codemode result alpha\\nbeta", out.String())
	}
}
