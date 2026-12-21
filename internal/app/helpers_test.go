package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bluespada/ox/internal/config"
	coreSessions "github.com/bluespada/ox/internal/core/sessions"
	"github.com/bluespada/ox/internal/schema/sessions"
	"github.com/bluespada/ox/internal/schema/transport"
)

const completionsSSE = `data: {"id":"chatcmpl-1","model":"m","choices":[{"index":0,"delta":{"content":"hello"}}]}

data: {"id":"chatcmpl-1","model":"m","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}

data: {"id":"chatcmpl-1","model":"m","choices":[],"usage":{"prompt_tokens":5,"completion_tokens":1,"total_tokens":6}}

data: [DONE]

`

const responsesSSE = `event: response.output_text.delta
data: {"type":"response.output_text.delta","output_index":0,"delta":"hello"}

event: response.output_item.done
data: {"type":"response.output_item.done","output_index":0,"item":{"type":"message","id":"msg_1","content":[{"type":"output_text","text":"hello"}]}}

event: response.completed
data: {"type":"response.completed","response":{"id":"resp_1","model":"m","status":"completed","usage":{"input_tokens":5,"output_tokens":1,"total_tokens":6}}}

`

const anthropicSSE = `event: message_start
data: {"type":"message_start","message":{"id":"msg_1","model":"m","usage":{"input_tokens":5,"output_tokens":1}}}

event: content_block_start
data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}

event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"hello"}}

event: content_block_stop
data: {"type":"content_block_stop","index":0}

event: message_delta
data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":2}}

event: message_stop
data: {"type":"message_stop"}

`

type capturedRequest struct {
	path   string
	header http.Header
	body   []byte
}

type requestLog struct {
	mu       sync.Mutex
	requests []capturedRequest
}

func (l *requestLog) add(req capturedRequest) {
	l.mu.Lock()
	l.requests = append(l.requests, req)
	l.mu.Unlock()
}

func (l *requestLog) all() []capturedRequest {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]capturedRequest, len(l.requests))
	copy(out, l.requests)
	return out
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("WriteFile(%s) error: %v", path, err)
	}
}

type testEnv struct {
	home         string
	cwd          string
	now          time.Time
	paths        config.LayerPaths
	sessionsRoot string
	env          map[string]string
}

func (e *testEnv) lookupEnv(name string) (string, bool) {
	value, ok := e.env[name]
	return value, ok
}

func (e *testEnv) deps(server *testServer, watcher eventWatcher) *runDeps {
	deps := runDeps{
		watcher:      watcher,
		cwd:          e.cwd,
		home:         e.home,
		now:          func() time.Time { return e.now },
		paths:        &e.paths,
		sessionsRoot: e.sessionsRoot,
		lookupEnv:    e.lookupEnv,
	}
	if server != nil {
		deps.httpClient = server.HTTPClient
	}
	return &deps
}

func setupConfig(t *testing.T, settings, models string) *testEnv {
	t.Helper()
	home := t.TempDir()
	cwd := t.TempDir()
	dir := filepath.Join(home, ".ox")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatalf("MkdirAll(%s) error: %v", dir, err)
	}
	writeFile(t, filepath.Join(dir, "settings.json"), settings)
	writeFile(t, filepath.Join(dir, "models.json"), models)
	return &testEnv{
		home: home,
		cwd:  cwd,
		now:  time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC),
		paths: config.LayerPaths{
			GlobalSettings:  filepath.Join(dir, "settings.json"),
			GlobalModels:    filepath.Join(dir, "models.json"),
			ProjectSettings: filepath.Join(cwd, ".ox", "settings.json"),
			ProjectModels:   filepath.Join(cwd, ".ox", "models.json"),
		},
		sessionsRoot: filepath.Join(dir, "sessions"),
		env:          map[string]string{},
	}
}

func providerModels(baseURL, wireAPI string) string {
	return fmt.Sprintf(`{
  "providers": {
    "test": {
      "name": "Test",
      "baseUrl": %q,
      "wireApi": %q,
      "key": "$OX_TEST_KEY",
      "headers": {"X-Custom": "$OX_TEST_HEADER"},
      "models": {"m": {"name": "Model", "reasoning": true, "maxOutput": 128}}
    }
  }
}`, baseURL, wireAPI)
}

func setupProvider(t *testing.T, baseURL, wireAPI string) *testEnv {
	t.Helper()
	env := setupConfig(t, `{"defaultModel":"test/m","defaultEffort":"high"}`, providerModels(baseURL, wireAPI))
	env.env["OX_TEST_KEY"] = "secret"
	env.env["OX_TEST_HEADER"] = "header-value"
	return env
}

type testServer struct {
	URL        string
	HTTPClient *http.Client
}

func newTestServer(t *testing.T, handler http.Handler) *testServer {
	t.Helper()
	server := &testServer{URL: "http://ox.test"}
	server.HTTPClient = &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		recorder := &testRecorder{header: make(http.Header)}
		handler.ServeHTTP(recorder, req)
		status := recorder.status
		if status == 0 {
			status = http.StatusOK
		}
		body := append([]byte(nil), recorder.body.Bytes()...)
		return &http.Response{
			StatusCode:    status,
			Status:        fmt.Sprintf("%d %s", status, http.StatusText(status)),
			Header:        recorder.header.Clone(),
			Body:          io.NopCloser(bytes.NewReader(body)),
			ContentLength: int64(len(body)),
			Request:       req,
		}, nil
	})}
	return server
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

type testRecorder struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (r *testRecorder) Header() http.Header { return r.header }

func (r *testRecorder) WriteHeader(code int) { r.status = code }

func (r *testRecorder) Write(p []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	return r.body.Write(p)
}

func (r *testRecorder) Flush() {}

func newRecordingSSEServer(t *testing.T, body string) (*testServer, *requestLog) {
	t.Helper()
	log := &requestLog{}
	server := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read request body: %v", err)
			return
		}
		log.add(capturedRequest{path: r.URL.Path, header: r.Header.Clone(), body: data})
		w.Header().Set("content-type", "text/event-stream")
		_, _ = io.WriteString(w, body)
	}))
	return server, log
}

type scriptedResponse struct {
	status int
	body   string
}

func newScriptedServer(t *testing.T, responses ...scriptedResponse) (*testServer, *requestLog) {
	t.Helper()
	log := &requestLog{}
	index := 0
	server := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read request body: %v", err)
			return
		}
		log.add(capturedRequest{path: r.URL.Path, header: r.Header.Clone(), body: data})
		if index >= len(responses) {
			t.Errorf("unexpected request %d", index+1)
			http.Error(w, "unexpected", http.StatusInternalServerError)
			return
		}
		response := responses[index]
		index++
		if response.status != 0 {
			w.WriteHeader(response.status)
		}
		if response.status == 0 || response.status == http.StatusOK {
			w.Header().Set("content-type", "text/event-stream")
		} else {
			w.Header().Set("content-type", "application/json")
		}
		_, _ = io.WriteString(w, response.body)
	}))
	return server, log
}

type fakeWatcher struct {
	events chan *config.Snapshot
	errs   chan error
}

func newFakeWatcher() *fakeWatcher {
	return &fakeWatcher{
		events: make(chan *config.Snapshot, 4),
		errs:   make(chan error, 4),
	}
}

func (f *fakeWatcher) Events() <-chan *config.Snapshot { return f.events }
func (f *fakeWatcher) Errors() <-chan error            { return f.errs }
func (f *fakeWatcher) Close() error                    { return nil }

func runTest(env *testEnv, server *testServer, opts Options, in io.Reader, out, errOut io.Writer, watcher eventWatcher) error {
	return run(context.Background(), opts, in, out, errOut, env.deps(server, watcher))
}

func sessionFilePaths(t *testing.T, env *testEnv) []string {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(env.sessionsRoot, "*", "session-*"))
	if err != nil {
		t.Fatalf("Glob sessions error: %v", err)
	}
	return matches
}

func sessionState(t *testing.T, env *testEnv) ([]transport.Message, []sessions.Entry) {
	t.Helper()
	root := env.sessionsRoot
	matches := sessionFilePaths(t, env)
	if len(matches) == 0 {
		return nil, nil
	}
	if len(matches) != 1 {
		t.Fatalf("session files = %d, want 1", len(matches))
	}
	base := strings.TrimPrefix(filepath.Base(matches[0]), "session-")
	parts := strings.SplitN(base, "_", 2)
	if len(parts) != 2 {
		t.Fatalf("session directory name = %q, want session-timestamp_id", base)
	}
	store, err := coreSessions.OpenStore(root, parts[1], coreSessions.StoreOptions{})
	if err != nil {
		t.Fatalf("OpenStore() error: %v", err)
	}
	defer func() { _ = store.Close() }()
	return store.Transcript(), store.Entries()
}

func decodeJSON(t *testing.T, data []byte, target any) {
	t.Helper()
	if err := json.Unmarshal(data, target); err != nil {
		t.Fatalf("json.Unmarshal error: %v\n%s", err, data)
	}
}

func assertEqual(t *testing.T, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %#v, want %#v", got, want)
	}
}
