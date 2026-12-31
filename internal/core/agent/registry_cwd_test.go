package agent

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/bluespada/ox/internal/core/sessions"
	"github.com/bluespada/ox/internal/transport"
)

func newCWDTestPool(t *testing.T) *Registry {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	hub := transport.New()
	t.Cleanup(hub.Close)
	rt := newTestManager()
	t.Cleanup(func() { _ = rt.Close(context.TODO()) })
	pool := newTestRegistryPool(context.Background(), hub, rt, &RegistryDeps{})
	t.Cleanup(pool.Close)
	return pool
}

func TestShouldUseClientCWDWhenCreatingFreshSession(t *testing.T) {
	pool := newCWDTestPool(t)
	cwd := t.TempDir()
	writePromptFile(t, filepath.Join(cwd, ".ox", "models.json"),
		`{"providers":{"openai":{"models":{"local":{"name":"Local"}}}}}`)

	ref, err := pool.NewAgent(context.Background(), "", "", cwd, false, false)
	if err != nil {
		t.Fatalf("NewAgent() error = %v", err)
	}

	svc := pool.agents[ref.SessionID]
	if svc.cwd != cwd {
		t.Fatalf("session cwd = %q, want %q", svc.cwd, cwd)
	}
	if prompt := waitForSnapshot(t, svc); prompt.CWD != cwd {
		t.Fatalf("prompt snapshot cwd = %v, want %q", prompt, cwd)
	}
	models, err := pool.Models(context.Background(), ref.SessionID, "")
	if err != nil {
		t.Fatalf("Models() error = %v", err)
	}
	if len(models) != 1 || models[0].Ref != "openai/local" {
		t.Fatalf("Models() = %+v, want openai/local from the session cwd", models)
	}
}

func TestShouldKeepRuntimeIsolatedWhenTwoSessionsHaveDifferentCWDS(t *testing.T) {
	pool := newCWDTestPool(t)
	cwdA := t.TempDir()
	cwdB := t.TempDir()
	writePromptFile(t, filepath.Join(cwdA, "alpha.go"), "package alpha")
	writePromptFile(t, filepath.Join(cwdB, "beta.go"), "package beta")

	refA, err := pool.NewAgent(context.Background(), "", "", cwdA, false, false)
	if err != nil {
		t.Fatalf("NewAgent(cwdA) error = %v", err)
	}
	refB, err := pool.NewAgent(context.Background(), "", "", cwdB, false, false)
	if err != nil {
		t.Fatalf("NewAgent(cwdB) error = %v", err)
	}

	filesA, err := pool.Mentions(context.Background(), refA.SessionID, "alpha", 5)
	if err != nil {
		t.Fatalf("Mentions(cwdA) error = %v", err)
	}
	filesB, err := pool.Mentions(context.Background(), refB.SessionID, "beta", 5)
	if err != nil {
		t.Fatalf("Mentions(cwdB) error = %v", err)
	}
	if len(filesA) != 1 || filesA[0].Path != "alpha.go" {
		t.Fatalf("Mentions(cwdA) = %+v, want alpha.go", filesA)
	}
	if len(filesB) != 1 || filesB[0].Path != "beta.go" {
		t.Fatalf("Mentions(cwdB) = %+v, want beta.go", filesB)
	}
}

func TestShouldUseStoredCWDWhenResumingSession(t *testing.T) {
	pool := newCWDTestPool(t)
	stored := t.TempDir()
	other := t.TempDir()
	root, err := sessions.DefaultRoot()
	if err != nil {
		t.Fatal(err)
	}
	store, err := sessions.CreateStore(root, stored, sessions.StoreOptions{})
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	sessionID := store.ID()
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	ref, err := pool.NewAgent(context.Background(), "", sessionID, other, true, false)
	if err != nil {
		t.Fatalf("NewAgent(resume) error = %v", err)
	}

	svc := pool.agents[ref.SessionID]
	if svc.cwd != stored {
		t.Fatalf("resumed session cwd = %q, want stored %q", svc.cwd, stored)
	}
	if prompt := waitForSnapshot(t, svc); prompt.CWD != stored {
		t.Fatalf("resumed prompt snapshot cwd = %v, want %q", prompt, stored)
	}
}

func TestShouldIgnoreRequestCWDWhenAttachingLiveSession(t *testing.T) {
	pool := newCWDTestPool(t)
	cwdA := t.TempDir()
	cwdB := t.TempDir()
	first, err := pool.NewAgent(context.Background(), "", "", cwdA, false, false)
	if err != nil {
		t.Fatalf("NewAgent(first) error = %v", err)
	}

	if _, err := pool.NewAgent(context.Background(), "", first.SessionID, cwdB, false, false); err != nil {
		t.Fatalf("NewAgent(attach) error = %v", err)
	}

	if got := pool.agents[first.SessionID].cwd; got != cwdA {
		t.Fatalf("attached session cwd = %q, want original %q", got, cwdA)
	}
}

func TestShouldRejectMissingCWDWhenCreatingFreshSession(t *testing.T) {
	pool := newCWDTestPool(t)

	_, err := pool.NewAgent(context.Background(), "", "", "", false, false)

	if !errors.Is(err, sessions.ErrMissingCWD) {
		t.Fatalf("NewAgent(empty cwd) error = %v, want sessions.ErrMissingCWD", err)
	}
}

func TestShouldRejectRelativeCWDWhenCreatingFreshSession(t *testing.T) {
	pool := newCWDTestPool(t)

	_, err := pool.NewAgent(context.Background(), "", "", "relative/path", false, false)

	if !errors.Is(err, sessions.ErrInvalidCWD) {
		t.Fatalf("NewAgent(relative cwd) error = %v, want sessions.ErrInvalidCWD", err)
	}
}

func TestShouldInheritParentCWDWhenSpawningChild(t *testing.T) {
	pool := newCWDTestPool(t)
	cwd := t.TempDir()
	parent, err := pool.NewAgent(context.Background(), "", "", cwd, false, false)
	if err != nil {
		t.Fatalf("NewAgent(parent) error = %v", err)
	}

	child, err := pool.Spawn(context.Background(), parent.SessionID, true, "")
	if err != nil {
		t.Fatalf("Spawn() error = %v", err)
	}

	if got := pool.agents[child.SessionID].cwd; got != cwd {
		t.Fatalf("child cwd = %q, want parent cwd %q", got, cwd)
	}
}
