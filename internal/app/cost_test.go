package app

import (
	"bytes"
	"strings"
	"testing"
)

func TestShouldPersistCostWhenModelConfigHasRates(t *testing.T) {
	server, _ := newRecordingSSEServer(t, completionsSSE)
	models := `{
  "providers": {
    "test": {
      "name": "Test",
      "baseUrl": "` + server.URL + `",
      "wireApi": "openai-completions",
      "key": "$OX_TEST_KEY",
      "models": {"m": {"name": "Model", "cost": {"input": 3, "output": 15, "cacheRead": 0.3, "cacheWrite": 3.75}}}
    }
  }
}`
	env := setupConfig(t, `{"defaultModel":"test/m"}`, models)
	env.env["OX_TEST_KEY"] = "secret"
	var out, errOut bytes.Buffer
	if err := runTest(env, server, Options{Prompt: "hi"}, strings.NewReader(""), &out, &errOut, nil); err != nil {
		t.Fatalf("run() error = %v", err)
	}
	_, entries := sessionState(t, env)
	if len(entries) != 2 {
		t.Fatalf("entries = %d, want 2", len(entries))
	}
	usage := entries[1].Usage
	if usage == nil || usage.Cost == nil {
		t.Fatalf("usage = %+v, want cost", usage)
	}
	// completionsSSE reports 5 prompt and 1 completion tokens.
	if want := 5*3.0/1e6 + 1*15.0/1e6; !floatNear(usage.Cost.Total, want) {
		t.Errorf("cost total = %v, want %v", usage.Cost.Total, want)
	}
}

func TestShouldLeaveCostNilWhenModelConfigHasNoRates(t *testing.T) {
	server, _ := newRecordingSSEServer(t, completionsSSE)
	env := setupProvider(t, server.URL, "openai-completions")
	var out, errOut bytes.Buffer
	if err := runTest(env, server, Options{Prompt: "hi"}, strings.NewReader(""), &out, &errOut, nil); err != nil {
		t.Fatalf("run() error = %v", err)
	}
	_, entries := sessionState(t, env)
	if len(entries) != 2 {
		t.Fatalf("entries = %d, want 2", len(entries))
	}
	if entries[1].Usage == nil {
		t.Fatal("usage = nil, want token usage")
	}
	if entries[1].Usage.Cost != nil {
		t.Errorf("cost = %+v, want nil for unpriced model", entries[1].Usage.Cost)
	}
}

func floatNear(a, b float64) bool {
	diff := a - b
	return diff > -1e-12 && diff < 1e-12
}
