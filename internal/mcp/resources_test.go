package mcp

import (
	"context"
	"encoding/json"
	"testing"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/bluespada/ox/internal/config"
)

// resourceServer starts an in-memory server that advertises resources.
func resourceServer(t *testing.T) (*sdkmcp.ClientSession, context.CancelFunc) {
	t.Helper()
	server := sdkmcp.NewServer(&sdkmcp.Implementation{Name: "docs", Version: "1.0"}, nil)
	server.AddResource(&sdkmcp.Resource{URI: "docs://guide", Name: "guide", MIMEType: "text/markdown"}, func(ctx context.Context, req *sdkmcp.ReadResourceRequest) (*sdkmcp.ReadResourceResult, error) {
		return &sdkmcp.ReadResourceResult{Contents: []*sdkmcp.ResourceContents{{URI: "docs://guide", MIMEType: "text/markdown", Text: "# Guide"}}}, nil
	})
	server.AddResource(&sdkmcp.Resource{URI: "ui://panel", Name: "panel", MIMEType: "text/html"}, func(ctx context.Context, req *sdkmcp.ReadResourceRequest) (*sdkmcp.ReadResourceResult, error) {
		return &sdkmcp.ReadResourceResult{}, nil
	})
	server.AddResourceTemplate(&sdkmcp.ResourceTemplate{URITemplate: "docs://page/{id}", Name: "page"}, func(ctx context.Context, req *sdkmcp.ReadResourceRequest) (*sdkmcp.ReadResourceResult, error) {
		return &sdkmcp.ReadResourceResult{}, nil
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

// resourceManager wires one resource-capable server into a started manager.
func resourceManager(t *testing.T) *Manager {
	t.Helper()
	session, cancel := resourceServer(t)
	t.Cleanup(cancel)
	conn := func(context.Context, *config.MCPServer, map[string]string, func()) (TransportPair, error) {
		return TransportPair{Session: session}, nil
	}
	m := NewManager(Options{Connector: conn})
	m.Start(context.Background(), config.MCPResult{Servers: []config.MCPServer{{
		Name: "docs", Transport: config.TransportStdio, Command: "/bin/true", Enabled: true, DeferredAll: true,
	}}})
	t.Cleanup(m.Close)
	waitState(t, m, func(s []ServerState) bool {
		return len(s) == 1 && s[0].Status == StatusConnected
	})
	return m
}

func TestShouldReportHasResourcesWhenServerAdvertises(t *testing.T) {
	m := resourceManager(t)
	states := m.States()
	if !states[0].HasResources {
		t.Fatalf("hasResources = false, want true")
	}
}

func TestShouldPublishResourceToolsWhenServerHasResources(t *testing.T) {
	m := resourceManager(t)
	names := map[string]bool{}
	for _, fn := range m.Functions() {
		names[fn.Definition().Name] = true
	}
	for _, want := range []string{ListResourcesTool, ListResourceTplsTool, ReadResourceTool} {
		if !names[want] {
			t.Fatalf("missing resource tool %q in %v", want, names)
		}
	}
}

func TestShouldNotPublishResourceToolsWhenNoServerHasResources(t *testing.T) {
	session, cancel := fakeServer(t)
	t.Cleanup(cancel)
	conn := func(context.Context, *config.MCPServer, map[string]string, func()) (TransportPair, error) {
		return TransportPair{Session: session}, nil
	}
	m := NewManager(Options{Connector: conn})
	m.Start(context.Background(), config.MCPResult{Servers: []config.MCPServer{{
		Name: "fake", Transport: config.TransportStdio, Command: "/bin/true", Enabled: true, DeferredAll: true,
	}}})
	t.Cleanup(m.Close)
	waitState(t, m, func(s []ServerState) bool { return len(s) == 1 && s[0].Status == StatusConnected })
	for _, fn := range m.Functions() {
		switch fn.Definition().Name {
		case ListResourcesTool, ListResourceTplsTool, ReadResourceTool:
			t.Fatalf("resource tool %q published without a resource server", fn.Definition().Name)
		}
	}
}

func TestShouldFilterMCPAppResourcesWhenListing(t *testing.T) {
	m := resourceManager(t)
	out, err := callResourceTool(t, m, ListResourcesTool, map[string]any{"server": "docs"})
	if err != nil {
		t.Fatal(err)
	}
	var payload struct {
		Server    string           `json:"server"`
		Resources []map[string]any `json:"resources"`
	}
	if err := json.Unmarshal([]byte(out), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Server != "docs" || len(payload.Resources) != 1 || payload.Resources[0]["uri"] != "docs://guide" {
		t.Fatalf("payload = %+v, want only docs://guide", payload)
	}
}

func TestShouldListTemplatesWhenAsked(t *testing.T) {
	m := resourceManager(t)
	out, err := callResourceTool(t, m, ListResourceTplsTool, map[string]any{"server": "docs"})
	if err != nil {
		t.Fatal(err)
	}
	var payload struct {
		Templates []map[string]any `json:"resourceTemplates"`
	}
	if err := json.Unmarshal([]byte(out), &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.Templates) != 1 || payload.Templates[0]["uriTemplate"] != "docs://page/{id}" {
		t.Fatalf("templates = %+v", payload.Templates)
	}
}

func TestShouldRejectCursorWithoutServer(t *testing.T) {
	m := resourceManager(t)
	if _, err := callResourceTool(t, m, ListResourcesTool, map[string]any{"cursor": "x"}); err == nil {
		t.Fatal("want an error for a cursor with no server")
	}
}

func TestShouldReadResourceTextWhenUriIsKnown(t *testing.T) {
	m := resourceManager(t)
	out, err := callResourceTool(t, m, ReadResourceTool, map[string]any{"server": "docs", "uri": "docs://guide"})
	if err != nil {
		t.Fatal(err)
	}
	if out != "# Guide" {
		t.Fatalf("got %q, want the guide text", out)
	}
}

func TestShouldNameServersWithResourcesWhenServerHasNone(t *testing.T) {
	m := resourceManager(t)
	_, err := callResourceTool(t, m, ListResourcesTool, map[string]any{"server": "other"})
	if err == nil {
		t.Fatal("want an error for a server with no resources")
	}
	if got := err.Error(); got != `MCP server "other" has no resources. Servers with resources: docs` {
		t.Fatalf("err = %q", got)
	}
}

func TestShouldRejectReadWithoutURIs(t *testing.T) {
	m := resourceManager(t)
	if _, err := callResourceTool(t, m, ReadResourceTool, map[string]any{"server": "docs"}); err == nil {
		t.Fatal("want an error for a missing uri")
	}
}

func TestShouldIgnoreUIResourcesWhenDecidingMCPApp(t *testing.T) {
	if !isMCPAppResource("ui://panel", "") {
		t.Fatal("ui:// must be filtered")
	}
	if !isMCPAppResource("docs://x", "text/html; profile=\"mcp-app\"") {
		t.Fatal("profile=mcp-app must be filtered")
	}
	if isMCPAppResource("docs://guide", "text/markdown") {
		t.Fatal("a plain resource must not be filtered")
	}
}

func callResourceTool(t *testing.T, m *Manager, name string, args map[string]any) (string, error) {
	t.Helper()
	for _, fn := range m.Functions() {
		if fn.Definition().Name != name {
			continue
		}
		raw, err := json.Marshal(args)
		if err != nil {
			t.Fatal(err)
		}
		out, err := fn.Call(context.Background(), raw)
		if err != nil {
			return "", err
		}
		text, _ := out.(string)
		return text, nil
	}
	t.Fatalf("tool %q not published", name)
	return "", nil
}
