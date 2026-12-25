package resolve

import (
	"os"
	"path/filepath"
	"testing"
)

func TestShouldUseXDGRuntimeDirWhenSetAndPresent(t *testing.T) {
	base := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", base)
	r, err := New(t.TempDir())
	if err != nil {
		t.Fatalf("New error: %v", err)
	}
	if got, want := r.RuntimeDir(), filepath.Join(base, "ox"); got != want {
		t.Errorf("RuntimeDir = %q, want %q", got, want)
	}
}

func TestShouldPlaceDaemonFilesUnderRuntimeDirWhenResolved(t *testing.T) {
	base := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", base)
	r, err := New(t.TempDir())
	if err != nil {
		t.Fatalf("New error: %v", err)
	}
	dir := filepath.Join(base, "ox")
	if got, want := r.Socket(), filepath.Join(dir, "ox.sock"); got != want {
		t.Errorf("Socket = %q, want %q", got, want)
	}
	if got, want := r.PIDFile(), filepath.Join(dir, "ox.pid"); got != want {
		t.Errorf("PIDFile = %q, want %q", got, want)
	}
	if got, want := r.LockFile(), filepath.Join(dir, "ox.lock"); got != want {
		t.Errorf("LockFile = %q, want %q", got, want)
	}
	if got, want := r.LogFile(), filepath.Join(dir, "ox.log"); got != want {
		t.Errorf("LogFile = %q, want %q", got, want)
	}
}

func TestShouldCreateRuntimeDirWith0700WhenMissing(t *testing.T) {
	base := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", base)
	r, err := New(t.TempDir())
	if err != nil {
		t.Fatalf("New error: %v", err)
	}
	dir, err := r.EnsureRuntimeDir()
	if err != nil {
		t.Fatalf("EnsureRuntimeDir error: %v", err)
	}
	if want := filepath.Join(base, "ox"); dir != want {
		t.Errorf("EnsureRuntimeDir = %q, want %q", dir, want)
	}
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatalf("Stat error: %v", err)
	}
	if got := info.Mode().Perm(); got != 0o700 {
		t.Errorf("runtime dir mode = %#o, want 0700", got)
	}
}

func TestShouldRejectRuntimeDirWithGroupBitsWhenEnsured(t *testing.T) {
	base := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", base)
	r, err := New(t.TempDir())
	if err != nil {
		t.Fatalf("New error: %v", err)
	}
	dir := r.RuntimeDir()
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatalf("MkdirAll error: %v", err)
	}
	if err := os.Chmod(dir, 0o750); err != nil {
		t.Fatalf("Chmod error: %v", err)
	}
	if _, err := r.EnsureRuntimeDir(); err == nil {
		t.Fatal("EnsureRuntimeDir error = nil, want error for group bits")
	}
}

func TestShouldRejectRuntimeDirWithOtherBitsWhenEnsured(t *testing.T) {
	base := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", base)
	r, err := New(t.TempDir())
	if err != nil {
		t.Fatalf("New error: %v", err)
	}
	dir := r.RuntimeDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatalf("MkdirAll error: %v", err)
	}
	if err := os.Chmod(dir, 0o705); err != nil {
		t.Fatalf("Chmod error: %v", err)
	}
	if _, err := r.EnsureRuntimeDir(); err == nil {
		t.Fatal("EnsureRuntimeDir error = nil, want error for other bits")
	}
}
