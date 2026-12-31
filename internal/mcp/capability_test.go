package mcp

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/bluespada/ox/internal/config"
)

// resourcesOnlyServer advertises resources and no tools capability.
func resourcesOnlyServer(t *testing.T) (*sdkmcp.ClientSession, context.CancelFunc) {
	t.Helper()
	server := sdkmcp.NewServer(&sdkmcp.Implementation{Name: "docs", Version: "1.0"}, &sdkmcp.ServerOptions{
		Capabilities: &sdkmcp.ServerCapabilities{Resources: &sdkmcp.ResourceCapabilities{}},
	})
	server.AddResource(&sdkmcp.Resource{URI: "docs://readme", Name: "readme", MIMEType: "text/plain"}, func(ctx context.Context, req *sdkmcp.ReadResourceRequest) (*sdkmcp.ReadResourceResult, error) {
		return &sdkmcp.ReadResourceResult{Contents: []*sdkmcp.ResourceContents{{URI: "docs://readme", Text: "ok"}}}, nil
	})
	ct, st := sdkmcp.NewInMemoryTransports()
	ctx, cancel := context.WithCancel(context.Background())
	go func() { _ = server.Run(ctx, st) }()
	client := sdkmcp.NewClient(&sdkmcp.Implementation{Name: "ox", Version: "1.0"}, nil)
	session, err := client.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	return session, cancel
}

func TestShouldNotListToolsWhenServerHasNoToolsCapability(t *testing.T) {
	session, cancel := resourcesOnlyServer(t)
	defer cancel()
	if caps := session.InitializeResult().Capabilities; caps.Tools != nil {
		t.Fatalf("fixture advertises tools: %+v", caps.Tools)
	}
	cfg := serverConfig("docs")
	fns, hasResources, err := listTools(context.Background(), &cfg, session, staticSession(session), nil)
	if err != nil {
		t.Fatalf("listTools: %v", err)
	}
	if len(fns) != 0 {
		t.Fatalf("functions = %d, want none without a tools capability", len(fns))
	}
	if !hasResources {
		t.Fatal("hasResources = false, want true for a resource-only server")
	}
}

func TestShouldKeepToolsWhenServerHasToolsCapability(t *testing.T) {
	session, cancel := fakeServer(t)
	defer cancel()
	cfg := serverConfig("fake")
	fns, hasResources, err := listTools(context.Background(), &cfg, session, staticSession(session), nil)
	if err != nil {
		t.Fatalf("listTools: %v", err)
	}
	if len(fns) != 3 {
		t.Fatalf("functions = %d, want 3", len(fns))
	}
	if hasResources {
		t.Fatal("hasResources = true, want false for a tools-only server")
	}
}

func TestShouldLetServerExitOnItsOwnBeforeSignallingGroup(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "signalled")
	script := writeServerScript(t, "trap 'echo term > "+marker+"' TERM\nread line\nexit 0\n")
	cfg := serverConfig("slow")
	cfg.Command = script
	transport := &commandTransport{cfg: &cfg, terminate: 500 * time.Millisecond}
	conn, err := transport.Connect(context.Background())
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	if err := conn.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("the server was signalled instead of being allowed to exit on a closed stdin")
	}
}

func TestShouldSignalGroupWhenServerIgnoresClosedStdin(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "signalled")
	script := writeServerScript(t, "trap 'echo term > "+marker+"' TERM\nread line\nsleep 30\n")
	cfg := serverConfig("stubborn")
	cfg.Command = script
	transport := &commandTransport{cfg: &cfg, terminate: 500 * time.Millisecond}
	conn, err := transport.Connect(context.Background())
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	if err := conn.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	raw, err := os.ReadFile(marker)
	if err != nil {
		t.Fatalf("marker: %v", err)
	}
	if !strings.Contains(string(raw), "term") {
		t.Fatalf("marker = %q, want SIGTERM recorded", raw)
	}
}

func writeServerScript(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "server.sh")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body), 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}

func serverConfig(name string) config.MCPServer {
	return config.MCPServer{Name: name, DeferredAll: true}
}
