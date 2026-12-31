package mcp

import (
	"context"
	"encoding/json"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/bluespada/ox/internal/config"
)

// sessionFarm hands out a fresh fake server per dial and remembers how to
// cancel the last one, so a test can simulate a transport drop.
type sessionFarm struct {
	t       *testing.T
	dials   atomic.Int64
	mu      sync.Mutex
	cancels []context.CancelFunc
}

func newSessionFarm(t *testing.T) *sessionFarm {
	return &sessionFarm{t: t}
}

func (f *sessionFarm) connect(context.Context, *config.MCPServer, map[string]string, func()) (TransportPair, error) {
	f.dials.Add(1)
	session, cancel := fakeServer(f.t)
	f.mu.Lock()
	f.cancels = append(f.cancels, cancel)
	f.mu.Unlock()
	f.t.Cleanup(cancel)
	return TransportPair{Session: session}, nil
}

func (f *sessionFarm) dropLast() {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.cancels) == 0 {
		f.t.Fatal("no session to drop")
	}
	f.cancels[len(f.cancels)-1]()
}

func startedWithFarm(t *testing.T, farm *sessionFarm) *Manager {
	t.Helper()
	m := NewManager(Options{Connector: farm.connect})
	m.Start(context.Background(), config.MCPResult{Servers: []config.MCPServer{{
		Name: "fake", Transport: config.TransportStdio, Command: "/bin/true", Enabled: true, DeferredAll: true,
	}}})
	t.Cleanup(m.Close)
	waitState(t, m, func(s []ServerState) bool { return len(s) == 1 && s[0].Status == StatusConnected })
	return m
}

func echoCall(t *testing.T, m *Manager) func(context.Context, json.RawMessage) (any, error) {
	t.Helper()
	for _, fn := range m.Functions() {
		if fn.Definition().Name == "mcp__fake__echo" {
			return fn.Call
		}
	}
	t.Fatal("echo tool not published")
	return nil
}

func TestShouldReturnLiveSessionWhenAcquireIsCalled(t *testing.T) {
	farm := newSessionFarm(t)
	m := startedWithFarm(t, farm)
	if _, err := m.Acquire(context.Background(), "fake"); err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	if got := farm.dials.Load(); got != 1 {
		t.Fatalf("dials = %d, want the live session reused", got)
	}
}

func TestShouldRejectAcquireWhenServerIsUnknown(t *testing.T) {
	farm := newSessionFarm(t)
	m := startedWithFarm(t, farm)
	if _, err := m.Acquire(context.Background(), "nope"); err == nil {
		t.Fatal("want an error for an unknown server")
	}
}

func TestShouldRejectAcquireWhenServerIsDisabled(t *testing.T) {
	farm := newSessionFarm(t)
	m := startedWithFarm(t, farm)
	m.SetEnabled("fake", false)
	waitState(t, m, func(s []ServerState) bool { return s[0].Status == StatusDisabled })
	if _, err := m.Acquire(context.Background(), "fake"); err == nil {
		t.Fatal("want an error for a disabled server")
	}
}

func TestShouldRejectAcquireBeforeManagerStarts(t *testing.T) {
	m := NewManager(Options{Connector: func(context.Context, *config.MCPServer, map[string]string, func()) (TransportPair, error) {
		return TransportPair{}, nil
	}})
	if _, err := m.Acquire(context.Background(), "fake"); err == nil {
		t.Fatal("want an error before Start")
	}
}

func TestShouldDialAgainWhenAcquireRunsAfterDrop(t *testing.T) {
	farm := newSessionFarm(t)
	m := startedWithFarm(t, farm)
	farm.dropLast()
	waitState(t, m, func(s []ServerState) bool { return s[0].Status == StatusDisconnected })
	if _, err := m.Acquire(context.Background(), "fake"); err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	if got := farm.dials.Load(); got != 2 {
		t.Fatalf("dials = %d, want a second dial after the drop", got)
	}
}

func TestShouldShareOneDialWhenCallersRaceAfterDrop(t *testing.T) {
	farm := newSessionFarm(t)
	m := startedWithFarm(t, farm)
	farm.dropLast()
	waitState(t, m, func(s []ServerState) bool { return s[0].Status == StatusDisconnected })
	done := make(chan error, 8)
	for i := 0; i < 8; i++ {
		go func() {
			_, err := m.Acquire(context.Background(), "fake")
			done <- err
		}()
	}
	for i := 0; i < 8; i++ {
		if err := <-done; err != nil {
			t.Fatalf("Acquire: %v", err)
		}
	}
	if got := farm.dials.Load(); got != 2 {
		t.Fatalf("dials = %d, want the start dial plus exactly one redial", got)
	}
}

func TestShouldCallToolAfterSessionDrop(t *testing.T) {
	farm := newSessionFarm(t)
	m := startedWithFarm(t, farm)
	call := echoCall(t, m)
	farm.dropLast()
	waitState(t, m, func(s []ServerState) bool { return s[0].Status == StatusDisconnected })
	v := m.view.Load()
	t.Logf("sessions=%d states=%+v dials=%d", len(v.sessions), m.States(), farm.dials.Load())
	raw, _ := json.Marshal(map[string]any{"text": "still here"})
	got, err := call(context.Background(), raw)
	t.Logf("after dials=%d states=%+v", farm.dials.Load(), m.States())
	if err != nil {
		t.Fatalf("Call: %v", err)
	}
	if got != "still here" {
		t.Fatalf("got = %#v, want the echoed text", got)
	}
	if farm.dials.Load() != 2 {
		t.Fatalf("dials = %d, want the call to redial once", farm.dials.Load())
	}
}

func TestShouldRejectCallWhenServerIsDisabled(t *testing.T) {
	farm := newSessionFarm(t)
	m := startedWithFarm(t, farm)
	call := echoCall(t, m)
	m.SetEnabled("fake", false)
	waitState(t, m, func(s []ServerState) bool { return s[0].Status == StatusDisabled })
	raw, _ := json.Marshal(map[string]any{"text": "x"})
	if _, err := call(context.Background(), raw); err == nil {
		t.Fatal("want an error once the server is disabled")
	}
}

func TestShouldDropToolsWhenSessionEnds(t *testing.T) {
	farm := newSessionFarm(t)
	m := startedWithFarm(t, farm)
	farm.dropLast()
	states := waitState(t, m, func(s []ServerState) bool { return s[0].Status == StatusDisconnected })
	if states[0].ToolCount != 0 {
		t.Fatalf("toolCount = %d, want 0 after the drop", states[0].ToolCount)
	}
	if got := len(m.Functions()); got != 0 {
		t.Fatalf("functions = %d, want 0 after the drop", got)
	}
}
