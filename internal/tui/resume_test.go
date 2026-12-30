package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/bluespada/ranch"
	"github.com/bluespada/ranch/pkg/rentest"

	"github.com/bluespada/ox/internal/protocol"
	tuistate "github.com/bluespada/ox/internal/tui/state"
)

func resetSessions(t *testing.T) {
	t.Helper()
	previous := tuistate.Sessions.Get()
	t.Cleanup(func() { tuistate.Sessions.Set(previous) })
	tuistate.Sessions.Set(tuistate.SessionsState{})
}

func TestShouldOpenResumePickerWithRowsFromTheServer(t *testing.T) {
	resetSessions(t)
	mem, hub, server := startTestServer(t)
	fake := newPoolFake()
	fake.useHub(hub)
	fake.sessionSummaries = []protocol.SessionSummary{
		{ID: "s-old", Title: "fix the parser", Model: "anthropic/claude", Effort: "high", Age: "2h"},
		{ID: "s-new", Title: "write docs", Model: "openai/gpt", Effort: "low", Age: "3d"},
	}
	server.RegisterActions(fake)
	app := NewTUI(&Options{Dial: testDialer(mem)})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	app.subscribe(ctx)
	waitFor(t, "attach", func() bool { return app.sessionID() == "session-1" })

	app.execCommand(protocol.TopicSessionsPicker, "")
	waitFor(t, "sessions rows", func() bool { return len(tuistate.Sessions.Get().Items) == 2 })

	state := tuistate.Sessions.Get()
	if !state.Open || state.Tab != 0 {
		t.Fatalf("state = %+v, want the picker open on the this-folder tab", state)
	}
	if fake.sessionsTab != 0 || fake.sessionsLimit != sessionsLimit {
		t.Fatalf("Sessions() called with tab=%d limit=%d, want tab 0 limit %d", fake.sessionsTab, fake.sessionsLimit, sessionsLimit)
	}
}

func TestShouldSwitchResumeScopeTabAndRefetch(t *testing.T) {
	resetSessions(t)
	mem, hub, server := startTestServer(t)
	fake := newPoolFake()
	fake.useHub(hub)
	fake.sessionSummaries = []protocol.SessionSummary{{ID: "s-old", Title: "fix the parser", Age: "2h"}}
	server.RegisterActions(fake)
	app := NewTUI(&Options{Dial: testDialer(mem)})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	app.subscribe(ctx)
	waitFor(t, "attach", func() bool { return app.sessionID() == "session-1" })

	app.execCommand(protocol.TopicSessionsPicker, "")
	waitFor(t, "sessions rows", func() bool { return len(tuistate.Sessions.Get().Items) == 1 })
	app.handleKey(ranch.Key{Code: ranch.KeyTab})
	waitFor(t, "scope tab", func() bool { return tuistate.Sessions.Get().Tab == 1 })
	waitFor(t, "refetch", func() bool { return fake.sessionsTab == 1 })
}

func TestShouldResumeTheSelectedSessionOnEnter(t *testing.T) {
	resetSessions(t)
	mem, hub, server := startTestServer(t)
	fake := newPoolFake()
	fake.useHub(hub)
	fake.sessionSummaries = []protocol.SessionSummary{
		{ID: "s-old", Title: "fix the parser", Age: "2h"},
		{ID: "s-new", Title: "write docs", Age: "3d"},
	}
	server.RegisterActions(fake)
	app := NewTUI(&Options{Dial: testDialer(mem)})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	app.subscribe(ctx)
	waitFor(t, "attach", func() bool { return app.sessionID() == "session-1" })

	app.execCommand(protocol.TopicSessionsPicker, "")
	waitFor(t, "sessions rows", func() bool { return len(tuistate.Sessions.Get().Items) == 2 })
	app.handleKey(ranch.Key{Code: ranch.KeyDown})
	if got := app.shell.Sessions.Selected(); got != 1 {
		t.Fatalf("Selected() = %d, want 1 after Down", got)
	}
	app.handleKey(ranch.Key{Code: ranch.KeyEnter})
	waitFor(t, "resumed session", func() bool { return app.sessionID() == "s-new" })
	if tuistate.Sessions.Get().Open {
		t.Fatal("picker still open after resuming a session")
	}
}

func TestShouldCloseResumePickerOnEscape(t *testing.T) {
	resetSessions(t)
	app := NewTUI(&Options{})
	app.execCommand(protocol.TopicSessionsPicker, "")
	if !tuistate.Sessions.Get().Open {
		t.Fatal("picker not open after /resume")
	}
	if !app.handleKey(ranch.Key{Code: ranch.KeyEsc}) {
		t.Fatal("Esc with the picker open was not consumed")
	}
	if tuistate.Sessions.Get().Open {
		t.Fatal("picker still open after Esc")
	}
}

func TestShouldCoverTheStatusLineWithResumeHints(t *testing.T) {
	resetSessions(t)
	app := NewTUI(&Options{})
	app.execCommand(protocol.TopicSessionsPicker, "")
	h := rentest.Render(t, app, rentest.Size{Width: 80, Height: 20})
	defer h.Close()
	if !h.WaitText("scope") || !h.WaitText("resume") {
		t.Fatalf("screen = %q, want the resume hints in the footer", h.Text())
	}
	app.closeResume()
	if !h.WaitFor(func() bool { return !strings.Contains(h.Text(), "scope") }) {
		t.Fatalf("screen = %q, want the status line back after closing", h.Text())
	}
}
