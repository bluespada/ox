package mcp

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bluespada/ox/internal/config"
	"github.com/bluespada/ox/internal/tools"
)

// waitState polls the published states until pred holds. The manager publishes
// through an atomic pointer, so polling is the only way to observe a change
// from another goroutine without a hook.
func waitState(t *testing.T, m *Manager, pred func([]ServerState) bool) []ServerState {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		states := m.States()
		if pred(states) {
			return states
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("states = %+v, never matched", m.States())
	return nil
}

func TestShouldPublishDisabledStatusWhenServerStartsDisabled(t *testing.T) {
	m := NewManager(Options{Connector: func(context.Context, *config.MCPServer, map[string]string, func()) (TransportPair, error) {
		t.Error("disabled server was dialed")
		return TransportPair{}, nil
	}})
	m.Start(context.Background(), config.MCPResult{Servers: []config.MCPServer{{Name: "off", Transport: config.TransportStdio, Command: "/bin/true", Enabled: false}}})
	defer m.Close()
	states := m.States()
	if len(states) != 1 || states[0].Status != StatusDisabled {
		t.Fatalf("states = %+v, want one disabled server", states)
	}
}

func TestShouldDropToolsAndDisableWhenSetEnabledFalse(t *testing.T) {
	session, cancel := fakeServer(t)
	defer cancel()
	conn := func(context.Context, *config.MCPServer, map[string]string, func()) (TransportPair, error) {
		return TransportPair{Session: session}, nil
	}
	m := NewManager(Options{Connector: conn})
	m.Start(context.Background(), config.MCPResult{Servers: []config.MCPServer{{Name: "fake", Transport: config.TransportStdio, Command: "/bin/true", Enabled: true, DeferredAll: true}}})
	defer m.Close()
	waitState(t, m, func(s []ServerState) bool { return len(s) == 1 && s[0].Status == StatusConnected })
	m.SetEnabled("fake", false)
	states := waitState(t, m, func(s []ServerState) bool { return s[0].Status == StatusDisabled })
	if states[0].ToolCount != 0 {
		t.Fatalf("toolCount = %d, want 0 after disabling", states[0].ToolCount)
	}
	if got := len(m.Functions()); got != 0 {
		t.Fatalf("functions = %d, want 0 after disabling", got)
	}
}

func TestShouldDialAgainWhenServerIsReEnabled(t *testing.T) {
	var dials atomic.Int64
	conn := func(context.Context, *config.MCPServer, map[string]string, func()) (TransportPair, error) {
		dials.Add(1)
		session, cancel := fakeServer(t)
		t.Cleanup(cancel)
		return TransportPair{Session: session}, nil
	}
	m := NewManager(Options{Connector: conn})
	m.Start(context.Background(), config.MCPResult{Servers: []config.MCPServer{{Name: "fake", Transport: config.TransportStdio, Command: "/bin/true", Enabled: true, DeferredAll: true}}})
	defer m.Close()
	waitState(t, m, func(s []ServerState) bool { return s[0].Status == StatusConnected })
	m.SetEnabled("fake", false)
	waitState(t, m, func(s []ServerState) bool { return s[0].Status == StatusDisabled })
	m.SetEnabled("fake", true)
	waitState(t, m, func(s []ServerState) bool { return s[0].Status == StatusConnected })
	if got := dials.Load(); got != 2 {
		t.Fatalf("dials = %d, want 2", got)
	}
}

func TestShouldReconnectWhenServerIsDisabledAndReconnectAsked(t *testing.T) {
	m := NewManager(Options{Connector: func(context.Context, *config.MCPServer, map[string]string, func()) (TransportPair, error) {
		t.Error("disabled server was dialed")
		return TransportPair{}, nil
	}})
	m.Start(context.Background(), config.MCPResult{Servers: []config.MCPServer{{Name: "off", Transport: config.TransportStdio, Command: "/bin/true", Enabled: false}}})
	defer m.Close()
	m.Reconnect("off")
	deadline := time.Now().Add(200 * time.Millisecond)
	for time.Now().Before(deadline) {
		if got := m.States()[0].Status; got != StatusDisabled {
			t.Fatalf("status = %q, want it to stay disabled", got)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestShouldPublishNeedsAuthWhenConnectReportsMissingSignIn(t *testing.T) {
	m := NewManager(Options{
		CredStore: &fakeCredStore{creds: map[string]config.Credential{}},
		Connector: func(context.Context, *config.MCPServer, map[string]string, func()) (TransportPair, error) {
			return TransportPair{}, signInRequiredError{name: "remote"}
		},
	})
	m.Start(context.Background(), config.MCPResult{Servers: []config.MCPServer{{Name: "remote", Transport: config.TransportHTTP, URL: "https://x.test/mcp", Enabled: true, OAuth: true}}})
	defer m.Close()
	states := waitState(t, m, func(s []ServerState) bool { return s[0].Status == StatusNeedsAuth })
	if states[0].Auth.Method != AuthOAuth {
		t.Fatalf("authMethod = %q, want oauth", states[0].Auth.Method)
	}
}

func TestShouldPublishTargetAndFileWhenServerStarts(t *testing.T) {
	m := NewManager(Options{
		CredStore: &fakeCredStore{creds: map[string]config.Credential{}},
		Connector: func(context.Context, *config.MCPServer, map[string]string, func()) (TransportPair, error) {
			return TransportPair{}, httpStatusError{status: 404}
		},
	})
	m.Start(context.Background(), config.MCPResult{Servers: []config.MCPServer{{
		Name: "remote", Transport: config.TransportHTTP, URL: "https://x.test/mcp",
		Enabled: true, Source: "/tmp/mcp.json", AuthProvider: "github",
	}}})
	defer m.Close()
	states := waitState(t, m, func(s []ServerState) bool { return s[0].Status == StatusFailed })
	if states[0].Target != "https://x.test/mcp" {
		t.Fatalf("target = %q", states[0].Target)
	}
	if states[0].File != "/tmp/mcp.json" {
		t.Fatalf("file = %q", states[0].File)
	}
	if states[0].Auth.Method != AuthProvider {
		t.Fatalf("auth = %+v, want provider", states[0].Auth)
	}
}

func TestShouldRepublishDeferredWhenOneToolChanges(t *testing.T) {
	session, cancel := fakeServer(t)
	defer cancel()
	conn := func(context.Context, *config.MCPServer, map[string]string, func()) (TransportPair, error) {
		return TransportPair{Session: session}, nil
	}
	m := NewManager(Options{Connector: conn})
	m.Start(context.Background(), config.MCPResult{Servers: []config.MCPServer{{Name: "fake", Transport: config.TransportStdio, Command: "/bin/true", Enabled: true, DeferredAll: true}}})
	defer m.Close()
	waitState(t, m, func(s []ServerState) bool { return s[0].Status == StatusConnected })
	m.SetDeferred("fake", "search", false)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		advertised := false
		for _, fn := range m.Functions() {
			if fn.Definition().Name == "mcp__fake__search" {
				advertised = !fn.Definition().Deferred
			}
		}
		if advertised {
			states := m.States()
			if states[0].Config.DeferredFor("search") {
				t.Fatal("config deferred for search = true, want false")
			}
			if !states[0].Config.DeferredFor("echo") {
				t.Fatal("config deferred for echo = false, want the server default true")
			}
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("search tool never became advertised")
}

func TestShouldRepublishToolsWhenServerAnnouncesChangedList(t *testing.T) {
	session, cancel := fakeServer(t)
	defer cancel()
	var notify func()
	conn := func(_ context.Context, _ *config.MCPServer, _ map[string]string, onTools func()) (TransportPair, error) {
		notify = onTools
		return TransportPair{Session: session}, nil
	}
	m := NewManager(Options{Connector: conn})
	m.Start(context.Background(), config.MCPResult{Servers: []config.MCPServer{{Name: "fake", Transport: config.TransportStdio, Command: "/bin/true", Enabled: true, DeferredAll: true}}})
	defer m.Close()
	waitState(t, m, func(s []ServerState) bool { return s[0].Status == StatusConnected })
	if notify == nil {
		t.Fatal("connector received no onToolsChanged callback")
	}
	notify()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if len(m.Functions()) == 3 {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("functions = %d, want 3 after the announcement", len(m.Functions()))
}

func TestShouldLeavePublishedStatesUnchangedWhenServerIsUnknown(t *testing.T) {
	m := NewManager(Options{Connector: func(context.Context, *config.MCPServer, map[string]string, func()) (TransportPair, error) {
		return TransportPair{}, nil
	}})
	m.Start(context.Background(), config.MCPResult{Servers: []config.MCPServer{{Name: "real", Transport: config.TransportStdio, Command: "/bin/true", Enabled: false}}})
	defer m.Close()
	m.SetEnabled("nope", true)
	m.SetDeferred("nope", "x", false)
	m.Reconnect("nope")
	time.Sleep(50 * time.Millisecond)
	if got := m.States(); len(got) != 1 || got[0].Name != "real" {
		t.Fatalf("states = %+v, want only the configured server", got)
	}
}

func TestShouldReportDisconnectedWhenLiveSessionEnds(t *testing.T) {
	session, cancel := fakeServer(t)
	conn := func(context.Context, *config.MCPServer, map[string]string, func()) (TransportPair, error) {
		return TransportPair{Session: session}, nil
	}
	m := NewManager(Options{Connector: conn})
	m.Start(context.Background(), config.MCPResult{Servers: []config.MCPServer{{Name: "fake", Transport: config.TransportStdio, Command: "/bin/true", Enabled: true, DeferredAll: true}}})
	defer m.Close()
	waitState(t, m, func(s []ServerState) bool { return s[0].Status == StatusConnected })
	cancel()
	states := waitState(t, m, func(s []ServerState) bool { return s[0].Status == StatusDisconnected })
	if states[0].ToolCount != 0 {
		t.Fatalf("toolCount = %d, want 0 after the drop", states[0].ToolCount)
	}
	if got := len(m.Functions()); got != 0 {
		t.Fatalf("functions = %d, want 0 after the drop", got)
	}
}

func TestShouldDialAgainWhenReconnectAsked(t *testing.T) {
	var dials atomic.Int64
	conn := func(context.Context, *config.MCPServer, map[string]string, func()) (TransportPair, error) {
		dials.Add(1)
		session, cancel := fakeServer(t)
		t.Cleanup(cancel)
		return TransportPair{Session: session}, nil
	}
	m := NewManager(Options{Connector: conn})
	m.Start(context.Background(), config.MCPResult{Servers: []config.MCPServer{{Name: "fake", Transport: config.TransportStdio, Command: "/bin/true", Enabled: true, DeferredAll: true}}})
	defer m.Close()
	waitState(t, m, func(s []ServerState) bool { return s[0].Status == StatusConnected })
	m.Reconnect("fake")
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if dials.Load() == 2 && m.States()[0].Status == StatusConnected {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("dials = %d states = %+v, want a second dial and a connected status", dials.Load(), m.States())
}

func TestShouldRenameSecondFunctionWhenOpcodeCollides(t *testing.T) {
	session, cancel := fakeServer(t)
	defer cancel()
	fns, err := FunctionsFor(context.Background(), &config.MCPServer{Name: "fake", DeferredAll: true}, session, nil)
	if err != nil {
		t.Fatal(err)
	}
	var echo tools.Function
	for _, fn := range fns {
		if fn.Definition().Name == "mcp__fake__echo" {
			echo = fn
		}
	}
	if echo == nil {
		t.Fatal("no echo tool in the listed set")
	}
	renamed := renameFunction(echo, "mcp__other__echo")
	if renamed.Definition().Name != "mcp__other__echo" {
		t.Fatalf("name = %q", renamed.Definition().Name)
	}
	if echo.Definition().Name != "mcp__fake__echo" {
		t.Fatalf("original name changed to %q, want the original kept", echo.Definition().Name)
	}
	raw, _ := json.Marshal(map[string]any{"text": "hello"})
	got, err := renamed.Call(context.Background(), raw)
	if err != nil {
		t.Fatal(err)
	}
	if got != "hello" {
		t.Fatalf("got = %#v, want the original tool still called", got)
	}
}
