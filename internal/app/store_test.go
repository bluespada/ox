package app

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/bluespada/ox/internal/core/sessions"
	"github.com/bluespada/ox/internal/schema/transport"
)

func TestShouldCreateNoSessionBeforeTheFirstTurnStarts(t *testing.T) {
	server, _ := newRecordingSSEServer(t, completionsSSE)
	env := setupProvider(t, server.URL, "openai-completions")
	var out, errOut bytes.Buffer
	if err := runTest(env, server, Options{NoSession: true}, strings.NewReader(""), &out, &errOut, nil); err != nil {
		t.Fatalf("run() error = %v", err)
	}
	if _, err := os.Stat(env.sessionsRoot); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("sessions root stat = %v, want not exist before a turn", err)
	}
}

func TestShouldCreateSessionWhenFirstTurnStarts(t *testing.T) {
	server, _ := newRecordingSSEServer(t, completionsSSE)
	env := setupProvider(t, server.URL, "openai-completions")
	var out, errOut bytes.Buffer
	if err := runTest(env, server, Options{}, strings.NewReader("first\nsecond\n"), &out, &errOut, nil); err != nil {
		t.Fatalf("run() error = %v", err)
	}
	if files := sessionFilePaths(t, env); len(files) != 1 {
		t.Fatalf("session files = %d, want one session across two turns", len(files))
	}
}

func newStoreTestApp(env *testEnv) *App {
	return &App{
		opts:         Options{},
		cwd:          env.cwd,
		home:         env.home,
		sessionsRoot: env.sessionsRoot,
		nowFunc:      func() time.Time { return env.now },
	}
}

func TestShouldStartNewSessionOnNextTurnWhenNewSessionCalled(t *testing.T) {
	env := setupConfig(t, "{}", "")
	a := newStoreTestApp(env)
	first, err := a.ensureStore()
	if err != nil {
		t.Fatalf("ensureStore() error = %v", err)
	}
	if again, err := a.ensureStore(); err != nil || again.ID() != first.ID() {
		t.Fatalf("ensureStore() second call = %v, %v, want the same session", again, err)
	}
	a.newSession()
	if a.activeStore() != nil {
		t.Fatal("activeStore() != nil after newSession, want the old session closed")
	}
	check, err := sessions.OpenStore(env.sessionsRoot, first.ID(), sessions.StoreOptions{ReadOnly: true})
	if err != nil {
		t.Fatalf("OpenStore(%s) error = %v, want the old session still readable", first.ID(), err)
	}
	_ = check.Close()
	second, err := a.ensureStore()
	if err != nil || second.ID() == first.ID() {
		t.Fatalf("ensureStore() after newSession = %v, %v, want a new session", second, err)
	}
}

func TestShouldSwitchActiveStoreWhenResumeSessionCalled(t *testing.T) {
	env := setupConfig(t, "{}", "")
	a := newStoreTestApp(env)
	first, err := a.ensureStore()
	if err != nil {
		t.Fatalf("ensureStore() error = %v", err)
	}
	if _, err := first.AppendMessage(&transport.Message{Role: transport.RoleUser, Text: "hello"}, sessions.MessageMeta{}); err != nil {
		t.Fatal(err)
	}
	a.newSession()
	if err := a.resumeSession(first.ID()); err != nil {
		t.Fatalf("resumeSession() error = %v", err)
	}
	if got := a.activeStore().ID(); got != first.ID() {
		t.Fatalf("activeStore().ID() = %q, want %q", got, first.ID())
	}
	if got := a.activeStore().Transcript(); len(got) != 1 || got[0].Text != "hello" {
		t.Fatalf("transcript = %+v, want hello", got)
	}
}

func TestShouldResolveSessionByExactIDPrefixOrSubstring(t *testing.T) {
	env := setupConfig(t, "{}", "")
	a := newStoreTestApp(env)
	store, err := a.ensureStore()
	if err != nil {
		t.Fatalf("ensureStore() error = %v", err)
	}
	if _, err := store.AppendMessage(&transport.Message{Role: transport.RoleUser, Text: "find me"}, sessions.MessageMeta{}); err != nil {
		t.Fatal(err)
	}
	if got, err := a.resolveSession(store.ID()); err != nil || got != store.ID() {
		t.Fatalf("resolveSession(exact) = %q, %v, want %q", got, err, store.ID())
	}
	if got, err := a.resolveSession(store.ID()[:8]); err != nil || got != store.ID() {
		t.Fatalf("resolveSession(prefix) = %q, %v, want %q", got, err, store.ID())
	}
	if got, err := a.resolveSession("find me"); err != nil || got != store.ID() {
		t.Fatalf("resolveSession(preview) = %q, %v, want %q", got, err, store.ID())
	}
	if _, err := a.resolveSession("nothing matches"); !errors.Is(err, errSessionNotFound) {
		t.Fatalf("resolveSession(miss) error = %v, want errSessionNotFound", err)
	}
}
