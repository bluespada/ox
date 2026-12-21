package edit

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bluespada/ox/internal/tools"
)

func writeEditFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
	return path
}

func readEditFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}
	return string(data)
}

func TestShouldReplaceUniqueMatchWhenEditing(t *testing.T) {
	dir := t.TempDir()
	path := writeEditFile(t, dir, "note.txt", "hello world\n")
	tool := New(dir)[0]

	got, err := tool.Call(context.Background(), json.RawMessage(`{"path":"note.txt","oldText":"world","newText":"ox"}`))
	if err != nil {
		t.Fatalf("Call() error = %v", err)
	}
	if got != "edited note.txt" {
		t.Fatalf("Call() = %q, want edited note.txt", got)
	}
	if content := readEditFile(t, path); content != "hello ox\n" {
		t.Fatalf("file = %q, want hello ox", content)
	}
}

func TestShouldRejectMissingOldTextWhenEditing(t *testing.T) {
	dir := t.TempDir()
	writeEditFile(t, dir, "note.txt", "hello world\n")
	tool := New(dir)[0]

	_, err := tool.Call(context.Background(), json.RawMessage(`{"path":"note.txt","oldText":"absent","newText":"x"}`))
	if err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("Call() error = %v, want not found error", err)
	}
}

func TestShouldRejectAmbiguousOldTextWhenEditing(t *testing.T) {
	dir := t.TempDir()
	writeEditFile(t, dir, "note.txt", "same same\n")
	tool := New(dir)[0]

	_, err := tool.Call(context.Background(), json.RawMessage(`{"path":"note.txt","oldText":"same","newText":"x"}`))
	if err == nil || !strings.Contains(err.Error(), "occurs 2 times") {
		t.Fatalf("Call() error = %v, want ambiguity error", err)
	}
}

func TestShouldRejectEmptyOldTextWhenEditing(t *testing.T) {
	tool := New(t.TempDir())[0]

	_, err := tool.Call(context.Background(), json.RawMessage(`{"path":"note.txt","oldText":"","newText":"x"}`))
	if !errors.Is(err, tools.ErrInvalidArguments) {
		t.Fatalf("Call() error = %v, want ErrInvalidArguments", err)
	}
}

func TestShouldApplyBothHunksWhenPatching(t *testing.T) {
	dir := t.TempDir()
	path := writeEditFile(t, dir, "note.txt", "one\ntwo\nthree\nfour\nfive\n")
	patch := `--- a/note.txt
+++ b/note.txt
@@ -1,5 +1,5 @@
 one
-two
+TWO
 three
-four
+FOUR
 five
`
	raw, err := json.Marshal(map[string]string{"path": "note.txt", "patch": patch})
	if err != nil {
		t.Fatalf("Marshal() error = %v", err)
	}
	tool := New(dir)[1]

	got, err := tool.Call(context.Background(), raw)
	if err != nil {
		t.Fatalf("Call() error = %v", err)
	}
	if got != "patched note.txt" {
		t.Fatalf("Call() = %q, want patched note.txt", got)
	}
	want := "one\nTWO\nthree\nFOUR\nfive\n"
	if content := readEditFile(t, path); content != want {
		t.Fatalf("file = %q, want %q", content, want)
	}
}

func TestShouldInsertLinesWhenPatchOldCountIsZero(t *testing.T) {
	dir := t.TempDir()
	path := writeEditFile(t, dir, "note.txt", "one\ntwo\n")
	patch := `@@ -0,0 +1,1 @@
+zero
`
	raw, err := json.Marshal(map[string]string{"path": "note.txt", "patch": patch})
	if err != nil {
		t.Fatalf("Marshal() error = %v", err)
	}
	tool := New(dir)[1]

	if _, err := tool.Call(context.Background(), raw); err != nil {
		t.Fatalf("Call() error = %v", err)
	}
	want := "zero\none\ntwo\n"
	if content := readEditFile(t, path); content != want {
		t.Fatalf("file = %q, want %q", content, want)
	}
}

func TestShouldRejectPatchWhenContextDoesNotMatch(t *testing.T) {
	dir := t.TempDir()
	writeEditFile(t, dir, "note.txt", "one\ntwo\nthree\n")
	patch := `@@ -1,3 +1,3 @@
 one
-WRONG
+two
 three
`
	raw, err := json.Marshal(map[string]string{"path": "note.txt", "patch": patch})
	if err != nil {
		t.Fatalf("Marshal() error = %v", err)
	}
	tool := New(dir)[1]

	_, err = tool.Call(context.Background(), raw)
	if err == nil || !strings.Contains(err.Error(), "removal mismatch") {
		t.Fatalf("Call() error = %v, want removal mismatch", err)
	}
}

func TestShouldRejectPatchWhenNoHunksPresent(t *testing.T) {
	dir := t.TempDir()
	writeEditFile(t, dir, "note.txt", "one\n")
	raw, err := json.Marshal(map[string]string{"path": "note.txt", "patch": "just text\n"})
	if err != nil {
		t.Fatalf("Marshal() error = %v", err)
	}
	tool := New(dir)[1]

	_, err = tool.Call(context.Background(), raw)
	if err == nil || !strings.Contains(err.Error(), "no hunks") {
		t.Fatalf("Call() error = %v, want no hunks error", err)
	}
}
