package app

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/bluespada/ox/internal/schema/transport"
)

func TestShouldUseFlagModelWhenSetOverDefaultModel(t *testing.T) {
	server, log := newRecordingSSEServer(t, completionsSSE)
	models := fmt.Sprintf(`{
  "providers": {
    "test": {
      "name": "Test",
      "baseUrl": %q,
      "wireApi": "openai-completions",
      "key": "sk",
      "models": {"m": {"name": "M"}, "m2": {"name": "M2"}}
    }
  }
}`, server.URL)
	env := setupConfig(t, `{"defaultModel":"test/m"}`, models)

	var out, errOut bytes.Buffer
	if err := runTest(env, server, Options{Model: "test/m2", Prompt: "hi"}, strings.NewReader(""), &out, &errOut, nil); err != nil {
		t.Fatalf("run() error = %v", err)
	}
	requests := log.all()
	if len(requests) != 1 {
		t.Fatalf("requests = %d, want 1", len(requests))
	}
	var body struct {
		Model string `json:"model"`
	}
	decodeJSON(t, requests[0].body, &body)
	if body.Model != "m2" {
		t.Errorf("model = %q, want m2", body.Model)
	}
}

func TestShouldReturnEnvNotSetErrorWhenProviderHeaderEnvMissing(t *testing.T) {
	env := setupConfig(t, `{"defaultModel":"test/m"}`,
		`{"providers":{"test":{"name":"Test","baseUrl":"http://example.test","wireApi":"openai-completions","key":"sk","headers":{"X-Custom":"$OX_TEST_MISSING_HEADER"},"models":{"m":{"name":"M"}}}}}`)
	var out, errOut bytes.Buffer
	err := runTest(env, nil, Options{Prompt: "hi"}, strings.NewReader(""), &out, &errOut, nil)
	if !errors.Is(err, ErrEnvNotSet) {
		t.Fatalf("Run() error = %v, want ErrEnvNotSet", err)
	}
	if !strings.Contains(err.Error(), "header X-Custom") {
		t.Errorf("Run() error = %q, want header X-Custom", err)
	}
}

func TestShouldPersistUserMessageWhenProviderRejectsRequest(t *testing.T) {
	server := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, `{"error":{"message":"boom"}}`, http.StatusInternalServerError)
	}))
	env := setupProvider(t, server.URL, "openai-completions")

	var out, errOut bytes.Buffer
	err := runTest(env, server, Options{Prompt: "hi"}, strings.NewReader(""), &out, &errOut, nil)
	var apiErr *transport.APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusInternalServerError {
		t.Fatalf("Run() error = %v, want *transport.APIError with status 500", err)
	}
	transcript, entries := sessionState(t, env)
	if len(transcript) != 1 || len(entries) != 1 {
		t.Errorf("session transcript/entries = %d/%d, want 1/1", len(transcript), len(entries))
	}
	if files := sessionFilePaths(t, env); len(files) != 1 {
		t.Errorf("session files = %v, want one session file", files)
	}
}
