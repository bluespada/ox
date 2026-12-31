package mcp

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func writeSharedConfig(t *testing.T, dir, content string) {
	t.Helper()
	path := filepath.Join(dir, ".ox", "mcp.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// isolateHome keeps the shared manager off the developer's real ~/.agents
// mcp.json, so a test never dials their servers.
func isolateHome(t *testing.T) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
}

func newSharedForTest(t *testing.T, dir string) *Shared {
	t.Helper()
	s := NewShared(context.Background(), dir, nil)
	t.Cleanup(s.Close)
	return s
}

func TestShouldRunOneManagerForTheWholeProcess(t *testing.T) {
	isolateHome(t)
	dir := t.TempDir()
	writeSharedConfig(t, dir, `{"s": {"command": "/bin/true", "args": []}}`)
	s := newSharedForTest(t, dir)
	mgr := s.mgr.Load()
	if mgr == nil {
		t.Fatal("no manager started for enabled servers")
	}
	s.Functions()
	if s.mgr.Load() != mgr {
		t.Fatal("Functions swapped the manager")
	}
}

func TestShouldReplaceManagerOnReload(t *testing.T) {
	isolateHome(t)
	dir := t.TempDir()
	writeSharedConfig(t, dir, `{"s": {"command": "/bin/true", "args": []}}`)
	s := newSharedForTest(t, dir)
	first := s.mgr.Load()
	s.Reload()
	second := s.mgr.Load()
	if second == nil {
		t.Fatal("reload left no manager")
	}
	if second == first {
		t.Fatal("reload kept the old manager")
	}
}

func TestShouldLeaveNoManagerWithoutEnabledServers(t *testing.T) {
	isolateHome(t)
	s := newSharedForTest(t, t.TempDir())
	if s.mgr.Load() != nil {
		t.Fatal("started a manager with no enabled server")
	}
	if s.Functions() != nil {
		t.Fatal("published functions with no enabled server")
	}
}

func TestShouldCloseOnceAndClearManager(t *testing.T) {
	isolateHome(t)
	dir := t.TempDir()
	writeSharedConfig(t, dir, `{"s": {"command": "/bin/true", "args": []}}`)
	s := newSharedForTest(t, dir)
	s.Close()
	if s.mgr.Load() != nil {
		t.Fatal("close kept the manager")
	}
	s.Close()
	if s.Functions() != nil {
		t.Fatal("closed shared still publishes functions")
	}
}
