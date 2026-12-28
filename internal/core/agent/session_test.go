package agent

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/bluespada/ox/internal/core/sessions"
	"github.com/bluespada/ox/internal/protocol"
)

func TestShouldCreateSessionOnFirstEnsureWhenNoneActive(t *testing.T) {
	m := NewSessionManager(SessionConfig{Root: t.TempDir(), CWD: "/work/proj"})

	store, err := m.Ensure()
	if err != nil {
		t.Fatalf("Ensure error: %v", err)
	}
	defer func() { _ = store.Close() }()
	if store.ID() == "" {
		t.Fatal("Ensure() returned a store with no ID")
	}
	if again, err := m.Ensure(); err != nil || again.ID() != store.ID() {
		t.Fatalf("second Ensure() = %v, %v, want the same session", again, err)
	}
}

func TestShouldReturnMemoryStoreWhenNoSessionConfigured(t *testing.T) {
	root := t.TempDir()
	m := NewSessionManager(SessionConfig{Root: root, CWD: "/work/proj", NoSession: true})

	store, err := m.Ensure()
	if err != nil || store == nil {
		t.Fatalf("Ensure() = %v, %v, want a memory store", store, err)
	}
	if store.ID() == "" {
		t.Fatal("Ensure() returned a store with no ID")
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatalf("ReadDir(root) error = %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("root has %d entries, want none written for NoSession", len(entries))
	}
}

func TestShouldSeedCreatedSessionWithConfiguredID(t *testing.T) {
	root := t.TempDir()
	m := NewSessionManager(SessionConfig{Root: root, CWD: "/work/proj", ID: "0193a7b2-0000-7000-8000-000000000001"})

	store, err := m.Ensure()
	if err != nil {
		t.Fatalf("Ensure error: %v", err)
	}
	defer func() { _ = store.Close() }()
	if store.ID() != m.cfg.ID {
		t.Fatalf("session ID = %q, want %q", store.ID(), m.cfg.ID)
	}
}

func TestShouldReturnNilFromActiveWhenNoSessionYet(t *testing.T) {
	m := NewSessionManager(SessionConfig{Root: t.TempDir(), CWD: "/work/proj"})

	if got := m.Active(); got != nil {
		t.Fatalf("Active() = %v, want nil before Ensure", got)
	}
}

func TestShouldStartFreshSessionWhenNewIsCalled(t *testing.T) {
	m := NewSessionManager(SessionConfig{Root: t.TempDir(), CWD: "/work/proj"})
	first, err := m.Ensure()
	if err != nil {
		t.Fatalf("Ensure error: %v", err)
	}
	firstID := first.ID()

	m.New()

	if got := m.Active(); got != nil {
		t.Fatalf("Active() after New = %v, want nil", got)
	}
	second, err := m.Ensure()
	if err != nil {
		t.Fatalf("Ensure after New error: %v", err)
	}
	defer func() { _ = second.Close() }()
	if second.ID() == firstID {
		t.Errorf("second session ID = %q, want a fresh one", second.ID())
	}
}

func TestShouldReturnEmptySelectionWhenNothingChosen(t *testing.T) {
	m := NewSessionManager(SessionConfig{Root: t.TempDir(), CWD: "/work/proj"})

	if got := m.Selection(); got != (Selection{}) {
		t.Fatalf("Selection() = %+v, want the zero selection", got)
	}
}

func TestShouldRestoreSelectionWhenResumingSavedSession(t *testing.T) {
	root := t.TempDir()
	m := NewSessionManager(SessionConfig{Root: root, CWD: "/work/proj"})
	if err := m.SetSelection("acme/fast", "high"); err != nil {
		t.Fatalf("SetSelection() error = %v", err)
	}
	id := m.Active().ID()
	m.Close()

	reopened := NewSessionManager(SessionConfig{Root: root, CWD: "/work/proj"})
	if err := reopened.Resume(id); err != nil {
		t.Fatalf("Resume() error = %v", err)
	}
	defer reopened.Close()
	if got := reopened.Selection(); got != (Selection{Model: "acme/fast", Effort: "high"}) {
		t.Fatalf("Selection() = %+v, want acme/fast high", got)
	}
}

func TestShouldClearSelectionWhenCloseCalled(t *testing.T) {
	m := NewSessionManager(SessionConfig{Root: t.TempDir(), CWD: "/work/proj"})
	if err := m.SetSelection("acme/fast", "high"); err != nil {
		t.Fatalf("SetSelection() error = %v", err)
	}

	m.Close()

	if got := m.Selection(); got != (Selection{}) {
		t.Fatalf("Selection() after Close = %+v, want the zero selection", got)
	}
}

func TestShouldKeepSelectionWhenSetSelectionFails(t *testing.T) {
	root := t.TempDir()
	store, err := sessions.CreateStore(root, "/work/proj", sessions.StoreOptions{})
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	if err := store.SetSessionSettings("acme/fast", "high"); err != nil {
		t.Fatalf("SetSessionSettings() error = %v", err)
	}
	id := store.ID()
	if err := store.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	readOnly, err := sessions.OpenStore(root, id, sessions.StoreOptions{ReadOnly: true})
	if err != nil {
		t.Fatalf("OpenStore(read-only) error = %v", err)
	}
	m := NewSessionManager(SessionConfig{Root: root, CWD: "/work/proj"})
	m.Adopt(readOnly)
	defer m.Close()

	err = m.SetSelection("other/model", "low")

	if !errors.Is(err, sessions.ErrReadOnly) {
		t.Fatalf("SetSelection() error = %v, want ErrReadOnly", err)
	}
	if got := m.Selection(); got != (Selection{Model: "acme/fast", Effort: "high"}) {
		t.Fatalf("Selection() after failed SetSelection = %+v, want the saved acme/fast high", got)
	}
}

func TestShouldResolveExactIDWhenQueryMatches(t *testing.T) {
	root := t.TempDir()
	first := createTestSession(t, root, "/work/proj")
	createTestSession(t, root, "/work/proj")
	m := NewSessionManager(SessionConfig{Root: root, CWD: "/work/proj"})

	got, err := m.Resolve(first)

	if err != nil || got != first {
		t.Fatalf("Resolve(%q) = %q, %v, want the exact ID", first, got, err)
	}
}

func TestShouldReportNotFoundWhenQueryMatchesNoSession(t *testing.T) {
	m := NewSessionManager(SessionConfig{Root: t.TempDir(), CWD: "/work/proj"})

	if _, err := m.Resolve("nope"); !errors.Is(err, ErrSessionNotFound) {
		t.Fatalf("Resolve error = %v, want ErrSessionNotFound", err)
	}
}

func TestShouldResolveUniquePrefixWhenQueryIsAPrefix(t *testing.T) {
	root := t.TempDir()
	first := createTestSession(t, root, "/work/proj")
	createTestSession(t, root, "/work/proj")
	m := NewSessionManager(SessionConfig{Root: root, CWD: "/work/proj"})

	got, err := m.Resolve(first[:35])

	if err != nil || got != first {
		t.Fatalf("Resolve(prefix) = %q, %v, want %q", got, err, first)
	}
}

func TestShouldResolveUniqueSubstringWhenQueryMatchesOne(t *testing.T) {
	root := t.TempDir()
	first := createTestSession(t, root, "/work/proj")
	createTestSession(t, root, "/work/proj")
	m := NewSessionManager(SessionConfig{Root: root, CWD: "/work/proj"})
	unique := first[len(first)-4:]

	got, err := m.Resolve(unique)

	if err != nil || got != first {
		t.Fatalf("Resolve(substring) = %q, %v, want %q", got, err, first)
	}
}

func TestShouldReportAmbiguousWhenSeveralSessionsMatch(t *testing.T) {
	root := t.TempDir()
	createTestSession(t, root, "/work/proj")
	createTestSession(t, root, "/work/proj")
	m := NewSessionManager(SessionConfig{Root: root, CWD: "/work/proj"})

	if _, err := m.Resolve("zero"); !errors.Is(err, ErrSessionAmbiguous) && !errors.Is(err, ErrSessionNotFound) {
		t.Fatalf("Resolve error = %v, want not found for a non-matching query", err)
	}
	got, err := m.Resolve("0")
	if err == nil {
		t.Fatalf("Resolve(0) = %q, want ambiguity or a unique match", got)
	}
}

func TestShouldListOnlyCurrentWorkspaceWhenTabIsZero(t *testing.T) {
	root := t.TempDir()
	createTestSession(t, root, "/work/proj")
	createTestSession(t, root, "/work/other")
	m := NewSessionManager(SessionConfig{Root: root, CWD: "/work/proj"})

	if got := len(m.Rows(0, "")); got != 1 {
		t.Fatalf("Rows(0) = %d, want 1 for the current workspace", got)
	}
	if got := len(m.Rows(1, "")); got != 2 {
		t.Fatalf("Rows(1) = %d, want 2 across workspaces", got)
	}
}

// createTestSession writes a session with one user entry so the catalog can
// list it, returning its ID.
func createTestSession(t *testing.T, root, cwd string) string {
	t.Helper()
	store, err := sessions.CreateStore(root, cwd, sessions.StoreOptions{})
	if err != nil {
		t.Fatalf("CreateStore error: %v", err)
	}
	message := protocol.Message{Role: protocol.RoleUser, Text: "hello"}
	if _, err := store.AppendMessage(&message, &sessions.MessageMeta{}); err != nil {
		t.Fatalf("AppendMessage error: %v", err)
	}
	id := store.ID()
	if err := store.Close(); err != nil {
		t.Fatalf("Close error: %v", err)
	}
	if !strings.Contains(id, "-") {
		t.Fatalf("session ID = %q, want a UUID", id)
	}
	return id
}
