package app

import (
	"bytes"
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/bluespada/ox/internal/config"
	"github.com/bluespada/ox/internal/core/agent"
	"github.com/bluespada/ox/internal/core/sessions"
	"github.com/bluespada/ox/internal/tui"
)

// adoptSessionManager builds a session manager holding store as its active
// session, for tests that open the store themselves.
func adoptSessionManager(env *testEnv, store *sessions.Store) *agent.SessionManager {
	m := agent.NewSessionManager(agent.SessionConfig{Root: env.sessionsRoot, CWD: env.cwd})
	m.Adopt(store)
	return m
}

// seededState builds a registry with one agent whose session manager already
// holds store, so a test that opened the store itself sees it through the
// handle.
func seededState(env *testEnv, store *sessions.Store, id string) *State {
	s := NewState(nil)
	s.AddAgent(&Agent{ID: agent.ID(id), Sessions: adoptSessionManager(env, store)})
	return s
}

type failingWriter struct {
	err error
}

func (w failingWriter) Write([]byte) (int, error) {
	return 0, w.err
}

type errorReader struct {
	err error
}

func (r errorReader) Read([]byte) (int, error) {
	return 0, r.err
}

type channelWriter struct {
	ch chan string
}

func (w channelWriter) Write(p []byte) (int, error) {
	w.ch <- string(p)
	return len(p), nil
}

func TestShouldReturnWriteErrorWhenListingEmptyModels(t *testing.T) {
	writeErr := errors.New("write failed")

	err := listModels(failingWriter{err: writeErr}, nil)
	if !errors.Is(err, writeErr) {
		t.Fatalf("listModels() error = %v, want write failed", err)
	}
}

func TestShouldReturnWriteErrorWhenListingConfiguredModels(t *testing.T) {
	writeErr := errors.New("write failed")
	models := &config.Models{Providers: map[string]config.Provider{
		"p": {Models: map[string]config.Model{"m": {Name: "M"}}},
	}}

	err := listModels(failingWriter{err: writeErr}, models)
	if !errors.Is(err, writeErr) {
		t.Fatalf("listModels() error = %v, want write failed", err)
	}
}

func TestShouldReturnContextErrorWhenLoopContextCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var out bytes.Buffer
	a := &App{term: tui.NewLine(strings.NewReader(""), &out), out: &out}

	err := a.runLoop(ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("runLoop() error = %v, want context.Canceled", err)
	}
}

func TestShouldReturnReadErrorWhenLoopReadFails(t *testing.T) {
	readErr := errors.New("read failed")
	var out bytes.Buffer
	a := &App{term: tui.NewLine(errorReader{err: readErr}, &out), out: &out}

	err := a.runLoop(context.Background())
	if !errors.Is(err, readErr) {
		t.Fatalf("runLoop() error = %v, want read failed", err)
	}
}

func TestShouldReturnWriteErrorWhenLoopCannotReportTurnError(t *testing.T) {
	writeErr := errors.New("err write failed")
	var out bytes.Buffer
	a := &App{
		snapshot: &config.Snapshot{Settings: &config.Settings{}},
		term:     tui.NewLine(strings.NewReader("hi\n"), &out),
		out:      &out,
		errOut:   failingWriter{err: writeErr},
	}

	err := a.runLoop(context.Background())
	if !errors.Is(err, writeErr) {
		t.Fatalf("runLoop() error = %v, want err write failed", err)
	}
	if got := out.String(); got != "" {
		t.Fatalf("out = %q, want empty", got)
	}
}

func TestShouldPrintWatcherErrorWhenWatchReceivesError(t *testing.T) {
	out := make(chan string, 1)
	a := &App{errOut: channelWriter{ch: out}}
	watcher := newFakeWatcher()
	stop := a.watch(context.Background(), watcher)

	watcher.errs <- errors.New("boom")
	got := <-out
	stop()
	if got != "ox: config: boom\n" {
		t.Fatalf("errOut = %q, want ox: config: boom", got)
	}
}

func TestShouldPersistUserMessageWhenOutputWriteFails(t *testing.T) {
	server, _ := newRecordingSSEServer(t, completionsSSE)
	env := setupProvider(t, server.URL, "openai-completions")
	writeErr := errors.New("write failed")
	var errOut bytes.Buffer

	err := runTest(env, server, Options{Prompt: "hi"}, strings.NewReader(""), failingWriter{err: writeErr}, &errOut, nil)
	if !errors.Is(err, writeErr) {
		t.Fatalf("run() error = %v, want write failed", err)
	}
	transcript, entries := sessionState(t, env)
	if len(transcript) != 1 || len(entries) != 1 {
		t.Fatalf("session transcript/entries = %d/%d, want 1/1", len(transcript), len(entries))
	}
}

func TestShouldReturnStoreErrorWhenStagingUserFails(t *testing.T) {
	server, _ := newRecordingSSEServer(t, completionsSSE)
	env := setupProvider(t, server.URL, "openai-completions")
	snapshot, err := config.LoadLayers(env.paths)
	if err != nil {
		t.Fatalf("LoadLayers() error = %v", err)
	}
	store, err := sessions.CreateStore(env.sessionsRoot, env.cwd, sessions.StoreOptions{
		Clock: func() time.Time { return env.now },
		Rand:  bytes.NewReader(bytes.Repeat([]byte{1}, 16)),
	})
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	if err := os.Remove(store.Path()); err != nil {
		t.Fatalf("Remove() error = %v", err)
	}
	if err := os.Mkdir(store.Path(), 0o700); err != nil {
		t.Fatalf("Mkdir() error = %v", err)
	}
	var out, errOut bytes.Buffer
	a := &App{
		opts:       Options{Prompt: "hi"},
		cwd:        env.cwd,
		home:       env.home,
		nowFunc:    func() time.Time { return env.now },
		term:       tui.NewLine(strings.NewReader(""), &out),
		out:        &out,
		errOut:     &errOut,
		httpClient: server.HTTPClient,
		lookupEnv:  env.lookupEnv,
		snapshot:   snapshot,
		agentID:    agent.ID("test-agent"),
		state:      seededState(env, store, "test-agent"),
	}

	err = a.runTurn(context.Background(), "hi")
	if err == nil || !strings.Contains(err.Error(), "sessions:") {
		t.Fatalf("runTurn() error = %v, want sessions error", err)
	}
	if got := out.String(); got != "" {
		t.Fatalf("out = %q, want empty", got)
	}
}

func TestShouldReturnNoModelErrorWhenSnapshotIsNil(t *testing.T) {
	_, err := selectModel(nil, "")
	if !errors.Is(err, ErrNoModel) {
		t.Fatalf("selectModel() error = %v, want ErrNoModel", err)
	}
}

func TestShouldEnableReasoningWhenModelConfigSetsTrue(t *testing.T) {
	enabled := true
	s := selection{modelID: "m", model: config.Model{MaxOutput: 32, Reasoning: &enabled}}

	got := s.transportModel()
	if got.ID != "m" || !got.Reasoning || got.MaxOutput != 32 {
		t.Fatalf("transportModel() = %+v, want m reasoning true maxOutput 32", got)
	}
}

func TestShouldDisableReasoningWhenModelConfigIsUnset(t *testing.T) {
	s := selection{modelID: "m", model: config.Model{MaxOutput: 32}}

	got := s.transportModel()
	if got.Reasoning {
		t.Fatalf("transportModel().Reasoning = true, want false")
	}
}

func TestShouldTrimBaseURLAndResolveHeadersWhenBuildingClientConfig(t *testing.T) {
	s := selection{
		providerID: "p",
		provider: config.Provider{
			BaseURL: "  http://example.test  ",
			Key:     "sk",
			Headers: map[string]string{"X-Custom": "$OX_TEST_HEADER"},
		},
	}
	lookup := func(name string) (string, bool) {
		if name == "OX_TEST_HEADER" {
			return "header-value", true
		}
		return "", false
	}

	got, err := s.clientConfig(nil, lookup)
	if err != nil {
		t.Fatalf("clientConfig() error = %v", err)
	}
	if got.BaseURL != "http://example.test" || got.APIKey != "sk" {
		t.Fatalf("clientConfig = %+v, want trimmed base URL and key sk", got)
	}
	if got.Headers["X-Custom"] != "header-value" {
		t.Fatalf("headers = %+v, want X-Custom header-value", got.Headers)
	}
}

func TestShouldReturnBaseShellNameWhenShellSet(t *testing.T) {
	a := &App{lookupEnv: func(name string) (string, bool) {
		if name == "SHELL" {
			return "/usr/bin/zsh", true
		}
		return "", false
	}}

	if got := a.shellName(); got != "zsh" {
		t.Fatalf("shellName() = %q, want zsh", got)
	}
}

func TestShouldReturnShWhenShellUnset(t *testing.T) {
	a := &App{lookupEnv: func(string) (string, bool) { return "", false }}

	if got := a.shellName(); got != "sh" {
		t.Fatalf("shellName() = %q, want sh", got)
	}
}
