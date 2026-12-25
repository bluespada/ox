//go:build !windows && !darwin

package resolve

import (
	"os"
	"path/filepath"
	"testing"
)

func TestShouldFallBackToTMPDIRWhenXDGRuntimeDirIsMissing(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", filepath.Join(tmp, "missing"))
	t.Setenv("TMPDIR", tmp)
	r, err := New(t.TempDir())
	if err != nil {
		t.Fatalf("New error: %v", err)
	}
	if got, want := r.RuntimeDir(), filepath.Join(tmp, "ox"); got != want {
		t.Errorf("RuntimeDir = %q, want %q", got, want)
	}
}

func TestShouldFallBackToTempDirWhenTMPDIRUnset(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", "")
	t.Setenv("TMPDIR", "")
	r, err := New(t.TempDir())
	if err != nil {
		t.Fatalf("New error: %v", err)
	}
	if got, want := r.RuntimeDir(), filepath.Join(os.TempDir(), "ox"); got != want {
		t.Errorf("RuntimeDir = %q, want %q", got, want)
	}
}
