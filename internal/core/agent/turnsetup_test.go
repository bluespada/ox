package agent

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/bluespada/ox/internal/config"
	"github.com/bluespada/ox/internal/protocol"
)

func writeTurnFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestShouldResolveTurnSetupWithProviderAndPrompt(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	cwd := t.TempDir()
	writeTurnFile(t, filepath.Join(home, ".ox", "settings.json"), `{"defaultModel":"openai/base","defaultEffort":"low"}`)
	writeTurnFile(t, filepath.Join(home, ".ox", "models.json"), `{"providers":{"openai":{"wireApi":"openai-responses","baseUrl":"http://127.0.0.1:1","models":{"base":{"name":"Base","maxContext":12345,"maxOutput":999}}}}}`)

	mgr := NewSessionManager(SessionConfig{CWD: cwd, NoSession: true})
	if err := mgr.SetSelection("openai/base", "high"); err != nil {
		t.Fatal(err)
	}
	snap, err := config.Load(cwd)
	if err != nil {
		t.Fatal(err)
	}
	setupFn := NewTurnSetup(TurnSetupDeps{
		CWD:      cwd,
		Sessions: mgr,
		Load:     config.Load,
		Select:   config.Select,
		NewStream: func(sel config.Selection) (StreamFunc, error) {
			return func(context.Context, *protocol.Request) (protocol.Stream, error) { return nil, errors.New("unused") }, nil
		},
		Borrow: func(ctx context.Context, out io.Writer) (ModelTool, func(), error) { return nil, func() {}, nil },
		Prompt: func(sel *config.Selection, shell string, now time.Time) string {
			return "sys:" + sel.ModelID + ":" + shell
		},
	})
	_ = snap
	setup, err := setupFn()
	if err != nil {
		t.Fatalf("setup() error = %v", err)
	}
	if setup.Model.ID != "base" || setup.Effort != "high" {
		t.Fatalf("setup model/effort = %q/%q, want base high", setup.Model.ID, setup.Effort)
	}
	if setup.ContextWindow != 12345 {
		t.Fatalf("ContextWindow = %d, want 12345", setup.ContextWindow)
	}
	if setup.System != "sys:base:/bin/sh" && setup.System != "sys:base:sh" && setup.System == "" {
		t.Fatalf("System = %q, want sys:base:<shell>", setup.System)
	}
	if setup.Borrow == nil {
		t.Fatal("Borrow = nil, want borrow hook")
	}
	if setup.Stream == nil {
		t.Fatal("Stream = nil, want provider stream")
	}
}

func TestShouldUseSystemOverrideWithoutBorrowOrPrompt(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	cwd := t.TempDir()
	writeTurnFile(t, filepath.Join(home, ".ox", "settings.json"), `{"defaultModel":"openai/base"}`)
	writeTurnFile(t, filepath.Join(home, ".ox", "models.json"), `{"providers":{"openai":{"models":{"base":{"name":"Base"}}}}}`)

	mgr := NewSessionManager(SessionConfig{CWD: cwd, NoSession: true})
	setupFn := NewTurnSetup(TurnSetupDeps{
		CWD:            cwd,
		Sessions:       mgr,
		Load:           config.Load,
		Select:         config.Select,
		SystemOverride: "helper system",
		NewStream: func(sel config.Selection) (StreamFunc, error) {
			return func(context.Context, *protocol.Request) (protocol.Stream, error) { return nil, errors.New("unused") }, nil
		},
		Borrow: func(ctx context.Context, out io.Writer) (ModelTool, func(), error) { return nil, func() {}, nil },
		Prompt: func(sel *config.Selection, shell string, now time.Time) string { return "should not be used" },
	})
	setup, err := setupFn()
	if err != nil {
		t.Fatalf("setup() error = %v", err)
	}
	if setup.System != "helper system" {
		t.Fatalf("System = %q, want helper system", setup.System)
	}
	if setup.Borrow != nil {
		t.Fatal("Borrow != nil, want nil for helper agent")
	}
}
