package app

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeModelsFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestShouldPrintModelsThroughTheLocalConnection(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	writeModelsFile(t, home+"/.ox/models.json", `{"providers":{"openai":{"models":{"gpt":{"name":"GPT","efforts":["low","high"]}}},"anthropic":{"models":{"claude":{"name":"Claude"}}}}}`)
	cwd := t.TempDir()
	app := NewApp(&Options{NoDaemon: true, NoSession: true})
	conn, err := app.wire(context.Background(), cwd, false, nil)
	if err != nil {
		t.Fatalf("wire() error = %v", err)
	}
	defer conn.Cleanup()
	var out bytes.Buffer
	if err := printModels(context.Background(), conn, cwd, true, &out); err != nil {
		t.Fatalf("printModels() error = %v", err)
	}
	want := "anthropic/claude\nopenai/gpt (low,high)\n"
	if out.String() != want {
		t.Fatalf("printModels() = %q, want %q", out.String(), want)
	}
	if strings.Count(out.String(), "\n") != 2 {
		t.Fatalf("printModels() wrote %d lines, want 2", strings.Count(out.String(), "\n"))
	}
}
