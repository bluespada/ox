package config

import (
	"path/filepath"
	"testing"
)

func TestShouldLoadWrappedMCPServersWhenMcpServersKeyPresent(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "mcp.json")
	writeMCPFile(t, path, "{\"mcpServers\":{\"exa\":{\"url\":\"https://example.com/mcp\"},\"playwright\":{\"command\":\"/bin/true\",\"args\":[\"--x\"]}}}")
	res := LoadMCPFiles([]MCPPath{{Path: path}})
	if len(res.Skipped) != 0 {
		t.Fatalf("skipped = %+v", res.Skipped)
	}
	if len(res.Servers) != 2 {
		t.Fatalf("servers = %+v", res.Servers)
	}
	if res.Servers[0].Name != "exa" || res.Servers[0].Transport != TransportHTTP {
		t.Fatalf("first = %+v", res.Servers[0])
	}
	if res.Servers[1].Name != "playwright" || res.Servers[1].Transport != TransportStdio {
		t.Fatalf("second = %+v", res.Servers[1])
	}
}

func TestShouldLoadFlatServersWhenNoWrapperPresent(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "mcp.json")
	writeMCPFile(t, path, "{\"exa\":{\"command\":\"/bin/true\"}}")
	res := LoadMCPFiles([]MCPPath{{Path: path}})
	if len(res.Servers) != 1 || res.Servers[0].Name != "exa" {
		t.Fatalf("servers = %+v skipped = %+v", res.Servers, res.Skipped)
	}
}

func TestShouldSkipOnlyBadEntryWhenWrapperMixesValidAndInvalid(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "mcp.json")
	writeMCPFile(t, path, "{\"mcpServers\":{\"good\":{\"command\":\"/bin/true\"},\"bad name\":{\"command\":\"/bin/true\"}}}")
	res := LoadMCPFiles([]MCPPath{{Path: path}})
	if len(res.Servers) != 1 || res.Servers[0].Name != "good" {
		t.Fatalf("servers = %+v", res.Servers)
	}
	if len(res.Skipped) != 1 || res.Skipped[0].Name != "bad name" {
		t.Fatalf("skipped = %+v", res.Skipped)
	}
}
