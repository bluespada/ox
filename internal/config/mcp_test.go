package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeMCPFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestShouldLoadStdioServerWhenCommandPresent(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "mcp.json")
	writeMCPFile(t, path, `{"exa":{"command":"/bin/true","args":["x"]}}`)
	res := LoadMCPFiles([]MCPPath{{Path: path}})
	if len(res.Servers) != 1 || res.Servers[0].Name != "exa" || res.Servers[0].Transport != TransportStdio {
		t.Fatalf("servers = %+v skipped=%v warnings=%v", res.Servers, res.Skipped, res.Warnings)
	}
}

func TestShouldLoadHTTPServerWhenURLPresent(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "mcp.json")
	writeMCPFile(t, path, `{"api":{"url":"https://example.com/mcp"}}`)
	res := LoadMCPFiles([]MCPPath{{Path: path}})
	if len(res.Servers) != 1 || res.Servers[0].Transport != TransportHTTP {
		t.Fatalf("servers = %+v skipped=%v", res.Servers, res.Skipped)
	}
}

func TestShouldReturnNoServersWhenFileMissing(t *testing.T) {
	res := LoadMCPFiles([]MCPPath{{Path: filepath.Join(t.TempDir(), "nope.json")}})
	if len(res.Servers) != 0 || len(res.Warnings) != 0 {
		t.Fatalf("servers=%+v warnings=%v", res.Servers, res.Warnings)
	}
}

func TestShouldReplaceGlobalWhenProjectDefinesSameServer(t *testing.T) {
	dir := t.TempDir()
	g := filepath.Join(dir, "g.json")
	p := filepath.Join(dir, "p.json")
	writeMCPFile(t, g, `{"s":{"command":"/bin/old"}}`)
	writeMCPFile(t, p, `{"s":{"command":"/bin/new"}}`)
	res := LoadMCPFiles([]MCPPath{{Path: g}, {Path: p, Project: true}})
	if len(res.Servers) != 1 || res.Servers[0].Command != "/bin/new" {
		t.Fatalf("servers = %+v", res.Servers)
	}
}

func TestShouldDefaultDeferredTrueWhenAbsent(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "mcp.json")
	writeMCPFile(t, path, `{"s":{"command":"/bin/true"}}`)
	res := LoadMCPFiles([]MCPPath{{Path: path}})
	if len(res.Servers) != 1 || !res.Servers[0].DeferredFor("anything") {
		t.Fatalf("servers = %+v skipped=%v", res.Servers, res.Skipped)
	}
}

func TestShouldAdvertiseAllWhenDeferredFalse(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "mcp.json")
	writeMCPFile(t, path, `{"s":{"command":"/bin/true","deferred":false}}`)
	res := LoadMCPFiles([]MCPPath{{Path: path}})
	if len(res.Servers) != 1 || res.Servers[0].DeferredFor("x") {
		t.Fatalf("servers = %+v skipped=%v", res.Servers, res.Skipped)
	}
}

func TestShouldAdvertiseListedToolWhenDeferredObject(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "mcp.json")
	writeMCPFile(t, path, `{"s":{"command":"/bin/true","deferred":{"search":false}}}`)
	res := LoadMCPFiles([]MCPPath{{Path: path}})
	if len(res.Servers) != 1 || res.Servers[0].DeferredFor("search") || !res.Servers[0].DeferredFor("other") {
		t.Fatalf("servers = %+v skipped=%v", res.Servers, res.Skipped)
	}
}

func TestShouldSkipServerWhenDeferredInvalid(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "mcp.json")
	writeMCPFile(t, path, `{"s":{"command":"/bin/true","deferred":"yes"},"ok":{"command":"/bin/true"}}`)
	res := LoadMCPFiles([]MCPPath{{Path: path}})
	if len(res.Servers) != 1 || res.Servers[0].Name != "ok" || len(res.Skipped) != 1 {
		t.Fatalf("servers=%+v skipped=%v", res.Servers, res.Skipped)
	}
}

func TestShouldSkipServerWhenCommandMissing(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "mcp.json")
	writeMCPFile(t, path, `{"s":{"type":"stdio"}}`)
	res := LoadMCPFiles([]MCPPath{{Path: path}})
	if len(res.Servers) != 0 || len(res.Skipped) != 1 {
		t.Fatalf("servers=%+v skipped=%v", res.Servers, res.Skipped)
	}
}

func TestShouldSkipServerWhenURLInvalid(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "mcp.json")
	writeMCPFile(t, path, `{"s":{"url":"://bad"}}`)
	res := LoadMCPFiles([]MCPPath{{Path: path}})
	if len(res.Servers) != 0 {
		t.Fatalf("servers=%+v skipped=%v", res.Servers, res.Skipped)
	}
}

func TestShouldSkipServerWhenTimeoutInvalid(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "mcp.json")
	writeMCPFile(t, path, `{"s":{"command":"/bin/true","timeout":0}}`)
	res := LoadMCPFiles([]MCPPath{{Path: path}})
	if len(res.Servers) != 0 {
		t.Fatalf("servers=%+v skipped=%v", res.Servers, res.Skipped)
	}
}

func TestShouldSkipServerWhenNameInvalid(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "mcp.json")
	writeMCPFile(t, path, `{"bad name":{"command":"/bin/true"}}`)
	res := LoadMCPFiles([]MCPPath{{Path: path}})
	if len(res.Servers) != 0 {
		t.Fatalf("servers=%+v skipped=%v", res.Servers, res.Skipped)
	}
}

func TestShouldWarnAndLoadOtherLayerWhenFileMalformed(t *testing.T) {
	dir := t.TempDir()
	g := filepath.Join(dir, "g.json")
	p := filepath.Join(dir, "p.json")
	writeMCPFile(t, g, "not json")
	writeMCPFile(t, p, `{"ok":{"command":"/bin/true"}}`)
	res := LoadMCPFiles([]MCPPath{{Path: g}, {Path: p, Project: true}})
	if len(res.Servers) != 1 || len(res.Warnings) != 1 {
		t.Fatalf("servers=%+v warnings=%v", res.Servers, res.Warnings)
	}
}

func TestShouldKeepDisabledStdioServerWhenEnabledFalse(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "mcp.json")
	writeMCPFile(t, path, `{"s":{"command":"/bin/true","enabled":false}}`)
	res := LoadMCPFiles([]MCPPath{{Path: path}})
	if len(res.Servers) != 1 || res.Servers[0].Enabled {
		t.Fatalf("servers=%+v skipped=%v", res.Servers, res.Skipped)
	}
}

func TestShouldRoundTripWrittenServer(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "mcp.json")
	srv := MCPServer{Name: "exa", Transport: TransportStdio, Command: "/bin/true", Args: []string{"a"}, Enabled: true, TimeoutMs: 30000}
	if err := UpsertMCPServer(path, &srv); err != nil {
		t.Fatal(err)
	}
	res := LoadMCPFiles([]MCPPath{{Path: path}})
	if len(res.Servers) != 1 || res.Servers[0].Command != "/bin/true" || res.Servers[0].Args[0] != "a" {
		t.Fatalf("servers = %+v", res.Servers)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm()&0o077 != 0 {
		t.Fatalf("mode = %o, want owner-only", info.Mode().Perm())
	}
	if !strings.Contains(string(mustRead(t, path)), "exa") {
		t.Fatal("file missing server")
	}
	// delete
	if err := DeleteMCPServer(path, "exa"); err != nil {
		t.Fatal(err)
	}
	res = LoadMCPFiles([]MCPPath{{Path: path}})
	if len(res.Servers) != 0 {
		t.Fatalf("after delete servers = %+v", res.Servers)
	}
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
