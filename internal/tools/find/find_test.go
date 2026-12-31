package find

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func tree(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	files := []string{
		"internal/tui/components/composer/composer.go",
		"internal/tui/components/composer/composer_test.go",
		"internal/tui/app.go",
		"internal/core/agent/registry.go",
		"README.md",
	}
	for _, f := range files {
		p := filepath.Join(dir, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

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

func TestShouldGroupFuzzyMatchesByDirectory(t *testing.T) {
	dir := tree(t)
	out := call(t, dir, `{"query":"composer"}`)
	if !strings.HasPrefix(out, "2 files · \"composer\" · fuzzy") {
		t.Fatalf("output = \n%s\nwant header with total", out)
	}
	if !strings.Contains(out, "internal/tui/components/composer/ (2)\n  composer.go\n  composer_test.go") {
		t.Fatalf("output = \n%s\nwant grouped by directory", out)
	}
}

func TestShouldRespectLimitAndReportTruncation(t *testing.T) {
	dir := tree(t)
	out := call(t, dir, `{"query":"o","limit":2}`)
	if !strings.Contains(out, "limit=2") || !strings.Contains(out, "narrow query/path") {
		t.Fatalf("output = \n%s\nwant truncation footer with limit", out)
	}
}

func TestShouldRejectEmptyQuery(t *testing.T) {
	tool := New(t.TempDir())[0]
	_, err := tool.Call(context.Background(), json.RawMessage(`{}`))
	if err == nil {
		t.Fatal("Call() error = nil, want error")
	}
}

func TestShouldMatchGlob(t *testing.T) {
	dir := tree(t)
	out := call(t, dir, `{"query":"*.go","mode":"glob"}`)
	if !strings.HasPrefix(out, "4 files") {
		t.Fatalf("output = \n%s\nwant 4 files", out)
	}
}
