package agent

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/bluespada/ox/internal/transport"
)

func TestShouldSearchMentionFilesFromTheAgentWorkingDirectory(t *testing.T) {
	ctx := context.Background()
	cwd := t.TempDir()
	writePromptFile(t, filepath.Join(cwd, "cmd", "ox", "main.go"), "package main")

	hub := transport.New()
	defer hub.Close()
	rt := newTestManager()
	defer func() { _ = rt.Close(context.TODO()) }()
	pool := newTestRegistryPool(ctx, hub, rt, &RegistryDeps{})
	defer pool.Close()
	ref, err := pool.NewAgent(ctx, "", "", cwd, false, false)
	if err != nil {
		t.Fatalf("NewAgent() error = %v", err)
	}
	files, err := pool.Mentions(ctx, ref.SessionID, "main", 5)
	if err != nil {
		t.Fatalf("Mentions() error = %v", err)
	}
	if len(files) != 1 || files[0].Path != "cmd/ox/main.go" {
		t.Fatalf("Mentions(main) = %+v, want cmd/ox/main.go", files)
	}
	if _, err := pool.Mentions(ctx, "missing", "main", 5); err == nil {
		t.Fatal("Mentions(missing) error = nil, want unknown agent")
	}
}
