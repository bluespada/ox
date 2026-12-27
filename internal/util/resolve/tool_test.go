package resolve

import (
	"path/filepath"
	"testing"
)

func TestShouldPlaceToolLogsUnderRuntimeDirByCallID(t *testing.T) {
	base := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", base)
	r, err := New(t.TempDir())
	if err != nil {
		t.Fatalf("New error: %v", err)
	}
	path, err := r.ToolLogFile("call_abc-123", "codemode")
	if err != nil {
		t.Fatalf("ToolLogFile error: %v", err)
	}
	want := filepath.Join(base, "ox", "tools-call-id", "call_abc-123", "codemode.log")
	if path != want {
		t.Fatalf("ToolLogFile = %q, want %q", path, want)
	}
}

func TestShouldSanitizeToolLogPathSegments(t *testing.T) {
	base := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", base)
	r, err := New(t.TempDir())
	if err != nil {
		t.Fatalf("New error: %v", err)
	}
	path, err := r.ToolLogFile("../call/id", "fs.read")
	if err != nil {
		t.Fatalf("ToolLogFile error: %v", err)
	}
	want := filepath.Join(base, "ox", "tools-call-id", ".._call_id", "fs.read.log")
	if path != want {
		t.Fatalf("ToolLogFile = %q, want %q", path, want)
	}
	dot, err := r.ToolLogFile("..", "")
	if err != nil {
		t.Fatalf("ToolLogFile error: %v", err)
	}
	if want := filepath.Join(base, "ox", "tools-call-id", "unknown", "unknown.log"); dot != want {
		t.Fatalf("ToolLogFile = %q, want %q", dot, want)
	}
}
