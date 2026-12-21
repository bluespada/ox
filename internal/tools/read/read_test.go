package read

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/bluespada/ox/internal/tools"
)

func writeTestFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
	return path
}

func TestShouldReadWholeFileWhenOffsetAndLimitOmitted(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, dir, "note.txt", "alpha\nbeta\ngamma\n")
	tool := New(dir)[0]

	got, err := tool.Call(context.Background(), json.RawMessage(`{"path":"note.txt"}`))
	if err != nil {
		t.Fatalf("Call() error = %v", err)
	}
	if got != "alpha\nbeta\ngamma" {
		t.Fatalf("Call() = %q, want three lines", got)
	}
}

func TestShouldReadSelectedLinesWhenOffsetAndLimitSet(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, dir, "note.txt", "alpha\nbeta\ngamma\ndelta\n")
	tool := New(dir)[0]

	got, err := tool.Call(context.Background(), json.RawMessage(`{"path":"note.txt","offset":2,"limit":2}`))
	if err != nil {
		t.Fatalf("Call() error = %v", err)
	}
	if got != "beta\ngamma" {
		t.Fatalf("Call() = %q, want beta\\ngamma", got)
	}
}

func TestShouldReturnEmptyWhenOffsetIsPastEnd(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, dir, "note.txt", "alpha\n")
	tool := New(dir)[0]

	got, err := tool.Call(context.Background(), json.RawMessage(`{"path":"note.txt","offset":5}`))
	if err != nil {
		t.Fatalf("Call() error = %v", err)
	}
	if got != "" {
		t.Fatalf("Call() = %q, want empty", got)
	}
}

func TestShouldRejectMissingPathWhenReading(t *testing.T) {
	tool := New(t.TempDir())[0]

	_, err := tool.Call(context.Background(), json.RawMessage(`{}`))
	if !errors.Is(err, tools.ErrInvalidArguments) {
		t.Fatalf("Call() error = %v, want ErrInvalidArguments", err)
	}
}

func TestShouldReturnErrorWhenFileDoesNotExist(t *testing.T) {
	tool := New(t.TempDir())[0]

	_, err := tool.Call(context.Background(), json.RawMessage(`{"path":"missing.txt"}`))
	if err == nil {
		t.Fatal("Call() error = nil, want error")
	}
}
