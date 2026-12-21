package write

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/bluespada/ox/internal/tools"
)

func TestShouldWriteContentAndCreateParentsWhenFileIsNew(t *testing.T) {
	dir := t.TempDir()
	tool := New(dir)[0]

	got, err := tool.Call(context.Background(), json.RawMessage(`{"path":"nested/dir/note.txt","content":"hello"}`))
	if err != nil {
		t.Fatalf("Call() error = %v", err)
	}
	if got != "wrote 5 bytes to nested/dir/note.txt" {
		t.Fatalf("Call() = %q, want wrote message", got)
	}
	data, err := os.ReadFile(filepath.Join(dir, "nested", "dir", "note.txt"))
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}
	if string(data) != "hello" {
		t.Fatalf("file = %q, want hello", data)
	}
}

func TestShouldOverwriteExistingFileWhenContentChanges(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "note.txt")
	if err := os.WriteFile(path, []byte("old content"), 0o600); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
	tool := New(dir)[0]

	if _, err := tool.Call(context.Background(), json.RawMessage(`{"path":"note.txt","content":"new"}`)); err != nil {
		t.Fatalf("Call() error = %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}
	if string(data) != "new" {
		t.Fatalf("file = %q, want new", data)
	}
}

func TestShouldRejectMissingPathWhenWriting(t *testing.T) {
	tool := New(t.TempDir())[0]

	_, err := tool.Call(context.Background(), json.RawMessage(`{"content":"x"}`))
	if !errors.Is(err, tools.ErrInvalidArguments) {
		t.Fatalf("Call() error = %v, want ErrInvalidArguments", err)
	}
}
