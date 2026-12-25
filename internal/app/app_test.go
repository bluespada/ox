package app

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bluespada/ox/internal/config"
	"github.com/bluespada/ox/internal/core/bus"
	"github.com/bluespada/ox/internal/schema/events"
	"github.com/bluespada/ox/internal/schema/events/payload"
	"github.com/bluespada/ox/internal/schema/transport"
	"github.com/bluespada/ox/internal/tui"
)

func TestShouldListConfiguredModelsWhenModelsFlagSet(t *testing.T) {
	env := setupConfig(t, `{}`, `{
  "providers": {
    "b": {"name": "B", "models": {"m2": {"name": "M2"}}},
    "a": {"name": "A", "models": {"m1": {"name": "M1"}}}
  }
}`)
	var out, errOut bytes.Buffer
	if err := runTest(env, nil, Options{Models: true}, strings.NewReader(""), &out, &errOut, nil); err != nil {
		t.Fatalf("run() error = %v", err)
	}
	if got, want := out.String(), "a/m1\nb/m2\n"; got != want {
		t.Errorf("out = %q, want %q", got, want)
	}
}

func TestShouldReportNoModelsWhenModelsFlagSetAndCatalogEmpty(t *testing.T) {
	env := setupConfig(t, `{}`, `{}`)
	var out, errOut bytes.Buffer
	if err := runTest(env, nil, Options{Models: true}, strings.NewReader(""), &out, &errOut, nil); err != nil {
		t.Fatalf("run() error = %v", err)
	}
	if got, want := out.String(), "models: none configured yet\n"; got != want {
		t.Errorf("out = %q, want %q", got, want)
	}
}

func TestShouldStreamAndPersistTurnWhenPromptGiven(t *testing.T) {
	server, log := newRecordingSSEServer(t, completionsSSE)
	env := setupProvider(t, server.URL, "openai-completions")
	var out, errOut bytes.Buffer
	if err := runTest(env, server, Options{Prompt: "hi"}, strings.NewReader(""), &out, &errOut, nil); err != nil {
		t.Fatalf("run() error = %v", err)
	}
	if got, want := out.String(), "hello\n"; got != want {
		t.Errorf("out = %q, want %q", got, want)
	}
	if errOut.Len() != 0 {
		t.Errorf("errOut = %q, want empty", errOut.String())
	}

	requests := log.all()
	if len(requests) != 1 {
		t.Fatalf("requests = %d, want 1", len(requests))
	}
	if requests[0].path != "/chat/completions" {
		t.Errorf("path = %q, want /chat/completions", requests[0].path)
	}
	if got := requests[0].header.Get("Authorization"); got != "Bearer secret" {
		t.Errorf("Authorization = %q, want Bearer secret", got)
	}
	if got := requests[0].header.Get("X-Custom"); got != "header-value" {
		t.Errorf("X-Custom = %q, want header-value", got)
	}
	var body struct {
		Model               string `json:"model"`
		ReasoningEffort     string `json:"reasoning_effort"`
		MaxCompletionTokens int    `json:"max_completion_tokens"`
		Messages            []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
	}
	decodeJSON(t, requests[0].body, &body)
	if body.Model != "m" || body.ReasoningEffort != "high" || body.MaxCompletionTokens != 128 {
		t.Errorf("body model/effort/max = %q/%q/%d, want m/high/128", body.Model, body.ReasoningEffort, body.MaxCompletionTokens)
	}
	if len(body.Messages) != 2 {
		t.Fatalf("messages = %+v, want system and user", body.Messages)
	}
	if body.Messages[0].Role != "system" || !strings.Contains(body.Messages[0].Content, "<tools>") {
		t.Errorf("system message = %+v, want system prompt with tools", body.Messages[0])
	}
	if body.Messages[1].Role != "user" || body.Messages[1].Content != "hi" {
		t.Errorf("user message = %+v, want user hi", body.Messages[1])
	}

	transcript, entries := sessionState(t, env)
	wantTranscript := []transport.Message{
		{Role: transport.RoleUser, Text: "hi"},
		{Role: transport.RoleAssistant, Text: "hello"},
	}
	assertEqual(t, transcript, wantTranscript)
	if len(entries) != 2 {
		t.Fatalf("entries = %d, want 2", len(entries))
	}
	if entries[1].Model != "m" || entries[1].StopReason != transport.StopReasonStop {
		t.Errorf("assistant meta = %q/%q, want m/stop", entries[1].Model, entries[1].StopReason)
	}
	if entries[1].Usage == nil || entries[1].Usage.TotalTokens != 6 {
		t.Errorf("assistant usage = %+v, want total 6", entries[1].Usage)
	}
}

func TestShouldDispatchToResponsesWhenProviderWireAPIResponses(t *testing.T) {
	server, log := newRecordingSSEServer(t, responsesSSE)
	env := setupProvider(t, server.URL, "openai-responses")
	var out, errOut bytes.Buffer
	if err := runTest(env, server, Options{Prompt: "hi"}, strings.NewReader(""), &out, &errOut, nil); err != nil {
		t.Fatalf("run() error = %v", err)
	}
	if got, want := out.String(), "hello\n"; got != want {
		t.Errorf("out = %q, want %q", got, want)
	}
	requests := log.all()
	if len(requests) != 1 || requests[0].path != "/responses" {
		t.Fatalf("requests = %+v, want one POST /responses", requests)
	}
}

func TestShouldDispatchToMessagesWhenProviderWireAPIAnthropic(t *testing.T) {
	server, log := newRecordingSSEServer(t, anthropicSSE)
	env := setupProvider(t, server.URL, "anthropic-messages")
	writeFile(t, filepath.Join(env.home, ".ox", "models.json"), strings.Replace(providerModels(server.URL, "anthropic-messages"), `"maxOutput": 128`, `"maxOutput": 16000`, 1))
	var out, errOut bytes.Buffer
	if err := runTest(env, server, Options{Prompt: "hi"}, strings.NewReader(""), &out, &errOut, nil); err != nil {
		t.Fatalf("run() error = %v", err)
	}
	if got, want := out.String(), "hello\n"; got != want {
		t.Errorf("out = %q, want %q", got, want)
	}
	requests := log.all()
	if len(requests) != 1 || requests[0].path != "/v1/messages" {
		t.Fatalf("requests = %+v, want one POST /v1/messages", requests)
	}
	if got := requests[0].header.Get("X-Api-Key"); got != "secret" {
		t.Errorf("X-Api-Key = %q, want secret", got)
	}
	if got := requests[0].header.Get("Anthropic-Version"); got != "2023-06-01" {
		t.Errorf("Anthropic-Version = %q, want 2023-06-01", got)
	}
}

func TestShouldKeepHistoryAcrossInteractiveTurnsWhenReadingStdin(t *testing.T) {
	server, log := newRecordingSSEServer(t, completionsSSE)
	env := setupProvider(t, server.URL, "openai-completions")
	var out, errOut bytes.Buffer
	err := runTest(env, server, Options{}, strings.NewReader("first\nsecond\n"), &out, &errOut, newFakeWatcher())
	if err != nil {
		t.Fatalf("run() error = %v", err)
	}
	if got, want := out.String(), "hello\nhello\n"; got != want {
		t.Errorf("out = %q, want %q", got, want)
	}
	requests := log.all()
	if len(requests) != 2 {
		t.Fatalf("requests = %d, want 2", len(requests))
	}
	var body struct {
		Messages []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
	}
	decodeJSON(t, requests[1].body, &body)
	if len(body.Messages) != 4 {
		t.Fatalf("second request messages = %+v, want 4", body.Messages)
	}
	if body.Messages[0].Role != "system" ||
		body.Messages[1].Role != "user" || body.Messages[1].Content != "first" ||
		body.Messages[2].Role != "assistant" || body.Messages[2].Content != "hello" ||
		body.Messages[3].Role != "user" || body.Messages[3].Content != "second" {
		t.Errorf("second request messages = %+v, want system/first/hello/second", body.Messages)
	}
	transcript, _ := sessionState(t, env)
	wantTranscript := []transport.Message{
		{Role: transport.RoleUser, Text: "first"},
		{Role: transport.RoleAssistant, Text: "hello"},
		{Role: transport.RoleUser, Text: "second"},
		{Role: transport.RoleAssistant, Text: "hello"},
	}
	assertEqual(t, transcript, wantTranscript)
}

func TestShouldUseInMemoryHistoryWhenNoSessionSet(t *testing.T) {
	server, log := newRecordingSSEServer(t, completionsSSE)
	env := setupProvider(t, server.URL, "openai-completions")
	var out, errOut bytes.Buffer
	err := runTest(env, server, Options{NoSession: true}, strings.NewReader("first\nsecond\n"), &out, &errOut, newFakeWatcher())
	if err != nil {
		t.Fatalf("run() error = %v", err)
	}
	if got, want := out.String(), "hello\nhello\n"; got != want {
		t.Errorf("out = %q, want %q", got, want)
	}
	requests := log.all()
	if len(requests) != 2 {
		t.Fatalf("requests = %d, want 2", len(requests))
	}
	var body struct {
		Messages []struct {
			Role string `json:"role"`
		} `json:"messages"`
	}
	decodeJSON(t, requests[1].body, &body)
	if len(body.Messages) != 4 {
		t.Fatalf("second request messages = %+v, want 4", body.Messages)
	}
	if body.Messages[0].Role != "system" {
		t.Errorf("message 0 = %+v, want system prompt", body.Messages[0])
	}
	if _, err := os.Stat(env.sessionsRoot); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("sessions dir stat error = %v, want not exist", err)
	}
}

func TestShouldReturnNoModelErrorWhenModelRefMissing(t *testing.T) {
	env := setupConfig(t, `{}`, `{}`)
	var out, errOut bytes.Buffer
	err := runTest(env, nil, Options{Prompt: "hi"}, strings.NewReader(""), &out, &errOut, nil)
	if !errors.Is(err, ErrNoModel) {
		t.Fatalf("run() error = %v, want ErrNoModel", err)
	}
}

func TestShouldReturnInvalidModelRefErrorWhenRefHasNoSlash(t *testing.T) {
	env := setupConfig(t, `{}`, `{}`)
	var out, errOut bytes.Buffer
	err := runTest(env, nil, Options{Model: "bad", Prompt: "hi"}, strings.NewReader(""), &out, &errOut, nil)
	if !errors.Is(err, ErrInvalidModelRef) {
		t.Fatalf("run() error = %v, want ErrInvalidModelRef", err)
	}
}

func TestShouldReturnProviderNotFoundErrorWhenProviderMissing(t *testing.T) {
	env := setupConfig(t, `{}`, `{}`)
	var out, errOut bytes.Buffer
	err := runTest(env, nil, Options{Model: "other/m", Prompt: "hi"}, strings.NewReader(""), &out, &errOut, nil)
	if !errors.Is(err, ErrProviderNotFound) {
		t.Fatalf("run() error = %v, want ErrProviderNotFound", err)
	}
}

func TestShouldReturnModelNotFoundErrorWhenModelMissing(t *testing.T) {
	env := setupConfig(t, `{"defaultModel":"test/missing"}`,
		`{"providers":{"test":{"name":"Test","baseUrl":"http://example.test","wireApi":"openai-completions","key":"sk","models":{}}}}`)
	var out, errOut bytes.Buffer
	err := runTest(env, nil, Options{Prompt: "hi"}, strings.NewReader(""), &out, &errOut, nil)
	if !errors.Is(err, ErrModelNotFound) {
		t.Fatalf("run() error = %v, want ErrModelNotFound", err)
	}
}

func TestShouldReturnUnknownWireAPIErrorWhenWireAPIBogus(t *testing.T) {
	env := setupConfig(t, `{"defaultModel":"test/m"}`,
		`{"providers":{"test":{"name":"Test","baseUrl":"http://example.test","wireApi":"bogus","key":"sk","models":{"m":{"name":"M"}}}}}`)
	var out, errOut bytes.Buffer
	err := runTest(env, nil, Options{Prompt: "hi"}, strings.NewReader(""), &out, &errOut, nil)
	if !errors.Is(err, ErrUnknownWireAPI) {
		t.Fatalf("run() error = %v, want ErrUnknownWireAPI", err)
	}
}

func TestShouldReturnEnvNotSetErrorWhenProviderKeyEnvMissing(t *testing.T) {
	env := setupConfig(t, `{"defaultModel":"test/m"}`,
		`{"providers":{"test":{"name":"Test","baseUrl":"http://example.test","wireApi":"openai-completions","key":"$OX_TEST_MISSING_KEY","models":{"m":{"name":"M"}}}}}`)
	var out, errOut bytes.Buffer
	err := runTest(env, nil, Options{Prompt: "hi"}, strings.NewReader(""), &out, &errOut, nil)
	if !errors.Is(err, ErrEnvNotSet) {
		t.Fatalf("run() error = %v, want ErrEnvNotSet", err)
	}
}

func TestShouldReloadSnapshotAndEmitEventWhenWatchedSettingsChange(t *testing.T) {
	env := setupConfig(t, `{"defaultModel":"test/m"}`, `{}`)
	cwd := env.cwd
	initial := &config.Snapshot{Settings: &config.Settings{DefaultModel: "test/m"}, Models: &config.Models{}}
	eventBus, err := bus.New(bus.Options{})
	if err != nil {
		t.Fatalf("bus.New error: %v", err)
	}
	t.Cleanup(func() {
		_ = eventBus.Shutdown(context.Background())
	})
	changed := make(chan payload.SettingChangedPayload, 1)
	if err := eventBus.On(events.EventSettingChanged, func(_ context.Context, p payload.SettingChangedPayload) {
		changed <- p
	}); err != nil {
		t.Fatalf("bus.On error: %v", err)
	}
	a := &App{cwd: cwd, errOut: io.Discard, bus: eventBus, snapshot: initial}
	watcher := newFakeWatcher()
	stop := a.watch(context.Background(), watcher)
	defer stop()

	watcher.events <- &config.Snapshot{Settings: &config.Settings{DefaultModel: "test/other"}, Models: &config.Models{}}
	got := <-changed
	if got.FileCwd != cwd {
		t.Errorf("EventSettingChanged cwd = %q, want %q", got.FileCwd, cwd)
	}
	if got, want := a.currentSnapshot().Settings.DefaultModel, "test/other"; got != want {
		t.Errorf("DefaultModel = %q, want %q", got, want)
	}
}

func TestShouldEmitDoneEventWhenTurnStreams(t *testing.T) {
	server, _ := newRecordingSSEServer(t, completionsSSE)
	env := setupProvider(t, server.URL, "openai-completions")
	snapshot, err := config.LoadLayers(env.paths)
	if err != nil {
		t.Fatalf("LoadLayers error: %v", err)
	}
	eventBus, err := bus.New(bus.Options{})
	if err != nil {
		t.Fatalf("bus.New error: %v", err)
	}
	t.Cleanup(func() {
		_ = eventBus.Shutdown(context.Background())
	})
	doneEvents := make(chan payload.TurnEvent, 1)
	if err := eventBus.On(events.EventDone, func(_ context.Context, ev payload.TurnEvent) {
		doneEvents <- ev
	}); err != nil {
		t.Fatalf("bus.On error: %v", err)
	}
	var out, errOut bytes.Buffer
	a := &App{opts: Options{Prompt: "hi"}, cwd: env.cwd, home: env.home, nowFunc: func() time.Time { return env.now }, term: tui.NewLine(strings.NewReader(""), &out), out: &out, errOut: &errOut, bus: eventBus, httpClient: server.HTTPClient, lookupEnv: env.lookupEnv, snapshot: snapshot}
	if err := a.runTurn(context.Background(), "hi"); err != nil {
		t.Fatalf("runTurn error: %v", err)
	}
	ev := <-doneEvents
	if ev.Message != "hello" {
		t.Errorf("done event message = %+v, want hello", ev.Message)
	}
}
