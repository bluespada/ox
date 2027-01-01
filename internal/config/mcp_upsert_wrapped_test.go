package config

import (
	"path/filepath"
	"testing"
)

func TestShouldUpsertServerInsideWrappedMCPFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mcp.json")
	writeMCPFile(t, path, `{"mcpServers":{"s":{"command":"/bin/true"}}}`)
	if err := UpsertMCPServer(path, &MCPServer{Name: "added", Transport: TransportHTTP, URL: "https://added.test/mcp", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	res := LoadMCPFiles([]MCPPath{{Path: path}})
	if len(res.Servers) != 2 {
		t.Fatalf("servers = %+v skipped = %+v", res.Servers, res.Skipped)
	}
	srv, ok := res.Find("added")
	if !ok || srv.URL != "https://added.test/mcp" {
		t.Fatalf("added = %+v ok = %v, want the new http server", srv, ok)
	}
	srv, ok = res.Find("s")
	if !ok || srv.Command != "/bin/true" {
		t.Fatalf("s = %+v ok = %v, want the original kept", srv, ok)
	}
}

func TestShouldReplaceServerInsideWrappedMCPFileWhenUpserted(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mcp.json")
	writeMCPFile(t, path, `{"mcpServers":{"s":{"command":"/bin/true"}}}`)
	if err := UpsertMCPServer(path, &MCPServer{Name: "s", Transport: TransportHTTP, URL: "https://new.test/mcp", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	res := LoadMCPFiles([]MCPPath{{Path: path}})
	if len(res.Servers) != 1 {
		t.Fatalf("servers = %+v skipped = %+v", res.Servers, res.Skipped)
	}
	srv, ok := res.Find("s")
	if !ok || srv.URL != "https://new.test/mcp" {
		t.Fatalf("s = %+v ok = %v, want it replaced with the new url", srv, ok)
	}
}

func TestShouldDeleteServerInsideWrappedMCPFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mcp.json")
	writeMCPFile(t, path, `{"mcpServers":{"s":{"command":"/bin/true"},"keep":{"command":"/bin/false"}}}`)
	if err := DeleteMCPServer(path, "s"); err != nil {
		t.Fatal(err)
	}
	res := LoadMCPFiles([]MCPPath{{Path: path}})
	if len(res.Servers) != 1 {
		t.Fatalf("servers = %+v skipped = %+v", res.Servers, res.Skipped)
	}
	srv, ok := res.Find("keep")
	if !ok || srv.Command != "/bin/false" {
		t.Fatalf("keep = %+v ok = %v, want the survivor kept", srv, ok)
	}
	if _, ok := res.Find("s"); ok {
		t.Fatal("s still present after delete")
	}
}

func TestShouldKeepServersWhenDeletingAbsentNameFromWrappedFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mcp.json")
	writeMCPFile(t, path, `{"mcpServers":{"s":{"command":"/bin/true"}}}`)
	if err := DeleteMCPServer(path, "absent"); err != nil {
		t.Fatal(err)
	}
	res := LoadMCPFiles([]MCPPath{{Path: path}})
	if len(res.Servers) != 1 {
		t.Fatalf("servers = %+v skipped = %+v", res.Servers, res.Skipped)
	}
}
