package config

import (
	"path/filepath"
	"testing"
)

func TestShouldToggleEnabledInWrappedMCPFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mcp.json")
	writeMCPFile(t, path, `{"mcpServers":{"s":{"command":"/bin/true","description":"keep me"},"other":{"url":"https://x.test/mcp"}}}`)
	if err := SetMCPEnabled(path, "s", false); err != nil {
		t.Fatal(err)
	}
	res := LoadMCPFiles([]MCPPath{{Path: path}})
	if len(res.Servers) != 2 {
		t.Fatalf("servers = %+v skipped = %+v", res.Servers, res.Skipped)
	}
	got := res.Find
	_ = got
	for _, srv := range res.Servers {
		if srv.Name == "s" && (srv.Enabled || srv.Description != "keep me") {
			t.Fatalf("server s = %+v, want disabled with description kept", srv)
		}
		if srv.Name == "other" && srv.URL != "https://x.test/mcp" {
			t.Fatalf("server other = %+v, want its url kept", srv)
		}
	}
}

func TestShouldWriteDeferredInWrappedMCPFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mcp.json")
	writeMCPFile(t, path, `{"mcpServers":{"s":{"command":"/bin/true"}}}`)
	if err := SetMCPDeferred(path, "s", false, nil); err != nil {
		t.Fatal(err)
	}
	res := LoadMCPFiles([]MCPPath{{Path: path}})
	if len(res.Servers) != 1 || res.Servers[0].DeferredFor("anything") {
		t.Fatalf("servers = %+v skipped = %+v", res.Servers, res.Skipped)
	}
}

func TestShouldReportNoServerStillWhenAbsentInWrappedFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mcp.json")
	writeMCPFile(t, path, `{"mcpServers":{"s":{"command":"/bin/true"}}}`)
	if err := SetMCPEnabled(path, "nope", true); err == nil {
		t.Fatal("want an error for an unknown server")
	}
}
