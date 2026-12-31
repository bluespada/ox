package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestShouldResolveAgentsLayersWhenDefaultPathsBuilt(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	cwd := filepath.Join(root, "pkg")
	if err := os.MkdirAll(cwd, 0o755); err != nil {
		t.Fatal(err)
	}
	paths, err := DefaultMCPPaths(cwd)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		filepath.Join(home, ".agents", "mcp.json"),
		filepath.Join(home, ".ox", "mcp.json"),
		filepath.Join(root, ".agents", "mcp.json"),
		filepath.Join(root, ".ox", "mcp.json"),
		filepath.Join(cwd, ".agents", "mcp.json"),
		filepath.Join(cwd, ".ox", "mcp.json"),
	}
	if len(paths) != len(want) {
		t.Fatalf("paths = %#v, want %v", paths, want)
	}
	for i := range want {
		if paths[i].Path != want[i] {
			t.Errorf("paths[%d] = %q, want %q", i, paths[i].Path, want[i])
		}
	}
	// Home layers are global; root and cwd layers are project.
	for i := 0; i < 2; i++ {
		if paths[i].Project {
			t.Errorf("paths[%d] project = true, want false (home layer)", i)
		}
	}
	for i := 2; i < len(paths); i++ {
		if !paths[i].Project {
			t.Errorf("paths[%d] project = false, want true", i)
		}
	}
}

func TestShouldDeduplicateMCPPathsWhenCWDIsProjectRoot(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	paths, err := DefaultMCPPaths(root)
	if err != nil {
		t.Fatal(err)
	}
	want := 4
	if len(paths) != want {
		t.Fatalf("paths = %#v, want %d entries", paths, want)
	}
	seen := map[string]bool{}
	for _, p := range paths {
		if seen[p.Path] {
			t.Errorf("duplicate path %q", p.Path)
		}
		seen[p.Path] = true
	}
}

func TestShouldReplaceAgentsServerWithProjectServerWhenLoaded(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	cwd := filepath.Join(root, "pkg")
	if err := os.MkdirAll(cwd, 0o755); err != nil {
		t.Fatal(err)
	}
	writeMCPFile(t, filepath.Join(home, ".agents", "mcp.json"), "{\"s\":{\"command\":\"/bin/old\"}}")
	writeMCPFile(t, filepath.Join(cwd, ".ox", "mcp.json"), "{\"s\":{\"command\":\"/bin/new\"}}")
	paths, err := DefaultMCPPaths(cwd)
	if err != nil {
		t.Fatal(err)
	}
	res := LoadMCPFiles(paths)
	if len(res.Servers) != 1 || res.Servers[0].Command != "/bin/new" {
		t.Fatalf("servers = %+v, want project override", res.Servers)
	}
}
