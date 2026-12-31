package grep

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func call(t *testing.T, dir, args string) string {
	t.Helper()
	tool := New(dir)[0]
	got, err := tool.Call(context.Background(), json.RawMessage(args))
	if err != nil {
		t.Fatalf("Call() error = %v", err)
	}
	s, _ := got.(string)
	return s
}

func fixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	write := func(rel, body string) {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("a/b.go", "package a\n\nfunc Run() {\n\treturn 1 // marker here\n}\n")
	write("a/c.go", "package a\n// marker again\n")
	write("bin.dat", "\x00\x01marker binary\n")
	return dir
}

func TestShouldGroupMatchesWithWindowsAndTotals(t *testing.T) {
	dir := fixture(t)
	out := call(t, dir, `{"pattern":"marker"}`)
	if !strings.Contains(out, "2 matches in 2 files") {
		t.Fatalf("output = \n%s\nwant totals header", out)
	}
	if !strings.Contains(out, "a/b.go (1)\n  4:  return 1 // marker here") {
		t.Fatalf("output = \n%s\nwant grouped file with line and snippet", out)
	}
	if strings.Contains(out, "bin.dat") {
		t.Fatalf("output = \n%s\nbinary file must be skipped", out)
	}
}

func TestShouldListFilesMode(t *testing.T) {
	dir := fixture(t)
	out := call(t, dir, `{"pattern":"marker","mode":"files"}`)
	if !strings.Contains(out, "a/b.go:1") || !strings.Contains(out, "a/c.go:1") {
		t.Fatalf("output = \n%s\nwant per-file counts", out)
	}
}

func TestShouldReportTruncation(t *testing.T) {
	dir := fixture(t)
	out := call(t, dir, `{"pattern":"marker","limit":1}`)
	if !strings.Contains(out, "limit=1") || !strings.Contains(out, "+1 more") {
		t.Fatalf("output = \n%s\nwant truncation footer", out)
	}
}

func TestShouldRejectEmptyPattern(t *testing.T) {
	tool := New(t.TempDir())[0]
	_, err := tool.Call(context.Background(), json.RawMessage(`{}`))
	if err == nil {
		t.Fatal("Call() error = nil, want error")
	}
}
