package anthropiccompat

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"testing"

	"github.com/bluespada/ox/internal/protocol"
)

type testURL struct {
	text   string
	server *testServer
}

func (u testURL) String() string { return u.text }

func (u testURL) withPath(path string) testURL {
	return testURL{text: u.text + path, server: u.server}
}

type testServer struct {
	URL        testURL
	HTTPClient *http.Client
}

func newTestServer(t *testing.T, handler http.Handler) *testServer {
	t.Helper()
	server := &testServer{}
	server.URL = testURL{text: "http://ox.test", server: server}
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

func (s *testServer) Close() {}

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

func sseServer(t *testing.T, body string) *testServer {
	t.Helper()
	return newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("content-type", "text/event-stream")
		_, _ = io.WriteString(w, body)
	}))
}

func newTestClient(url testURL) *Client {
	return New(protocol.ClientConfig{
		BaseURL:    url.text,
		APIKey:     "sk-ant",
		HTTPClient: url.server.HTTPClient,
	})
}

func collectEvents(t *testing.T, stream protocol.Stream) []protocol.StreamEvent {
	t.Helper()
	defer func() { _ = stream.Close() }()
	var events []protocol.StreamEvent
	for {
		ev, err := stream.Next()
		if errors.Is(err, io.EOF) {
			return events
		}
		if err != nil {
			t.Fatalf("Next error: %v", err)
		}
		// Live usage events are covered by their own test; the other tests
		// assert the content stream sequence.
		if ev.Type == protocol.EventUsage {
			continue
		}
		events = append(events, ev)
	}
}

func assertJSONEqual(t *testing.T, got []byte, want string) {
	t.Helper()
	var gotValue any
	if err := json.Unmarshal(got, &gotValue); err != nil {
		t.Fatalf("decode actual JSON: %v\n%s", err, got)
	}
	var wantValue any
	if err := json.Unmarshal([]byte(want), &wantValue); err != nil {
		t.Fatalf("decode expected JSON: %v", err)
	}
	if !reflect.DeepEqual(gotValue, wantValue) {
		t.Errorf("JSON mismatch\ngot:  %s\nwant: %s", got, want)
	}
}
