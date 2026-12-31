package mcp

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/bluespada/ox/internal/config"
)

func TestShouldPublishToolsWhenManagerStarts(t *testing.T) {
	session, cancel := fakeServer(t)
	defer cancel()
	m := NewManager(Options{Connector: func(ctx context.Context, cfg *config.MCPServer, headers map[string]string, onTools func()) (TransportPair, error) {
		return TransportPair{Session: session}, nil
	}})
	m.Start(context.Background(), config.MCPResult{Servers: []config.MCPServer{{Name: "fake", Transport: config.TransportStdio, Command: "/bin/true", Enabled: true, DeferredAll: true}}})
	defer m.Close()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if len(m.Functions()) == 3 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("functions = %d, want 3", len(m.Functions()))
}

func TestShouldNotBlockWhenConnectHangs(t *testing.T) {
	m := NewManager(Options{Connector: func(ctx context.Context, cfg *config.MCPServer, headers map[string]string, onTools func()) (TransportPair, error) {
		<-ctx.Done()
		return TransportPair{}, ctx.Err()
	}})
	start := time.Now()
	m.Start(context.Background(), config.MCPResult{Servers: []config.MCPServer{{Name: "hang", Transport: config.TransportStdio, Command: "/bin/true", Enabled: true, TimeoutMs: 30000}}})
	if elapsed := time.Since(start); elapsed > 200*time.Millisecond {
		t.Fatalf("Start blocked %v", elapsed)
	}
	m.Close()
}

func TestShouldSkipDisabledServerWhenStarting(t *testing.T) {
	called := false
	m := NewManager(Options{Connector: func(ctx context.Context, cfg *config.MCPServer, headers map[string]string, onTools func()) (TransportPair, error) {
		called = true
		return TransportPair{}, nil
	}})
	m.Start(context.Background(), config.MCPResult{Servers: []config.MCPServer{{Name: "off", Transport: config.TransportStdio, Command: "/bin/true", Enabled: false}}})
	m.Close()
	if called {
		t.Fatal("disabled server was dialed")
	}
}

func TestShouldExpandEnvReferenceWhenResolving(t *testing.T) {
	t.Setenv("OX_MCP_TEST_TOKEN", "sekret")
	got := expandRef("$OX_MCP_TEST_TOKEN")
	if got != "sekret" {
		t.Fatalf("got = %q", got)
	}
	got = expandRef("${OX_MISSING_VAR_XYZ:-fallback}")
	if got != "fallback" {
		t.Fatalf("got = %q, want fallback", got)
	}
	if strings.Contains(got, "sekret") {
		t.Fatal("leak")
	}
}

func TestShouldResolveBearerFromAuthWhenKeyringHasValue(t *testing.T) {
	header, err := BearerFor(&config.MCPServer{Name: "fake", APIKey: "$UNSET_XYZ"}, fakeAuth{value: "tok123"})
	if err != nil {
		t.Fatal(err)
	}
	if header != "tok123" {
		t.Fatalf("header = %q", header)
	}
}

type fakeAuth struct{ value string }

func (f fakeAuth) Resolve(providerID, cfgKey string) (string, error) { return f.value, nil }
