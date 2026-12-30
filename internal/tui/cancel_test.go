package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/bluespada/ranch"
	"github.com/bluespada/ranch/pkg/rentest"

	"github.com/bluespada/ox/internal/protocol"
	tuistate "github.com/bluespada/ox/internal/tui/state"
)

func TestShouldCancelTheRunningTurnOnEscape(t *testing.T) {
	previous := tuistate.Indicator.Get()
	previousView := tuistate.View.Get()
	t.Cleanup(func() {
		tuistate.Indicator.Set(previous)
		tuistate.View.Set(previousView)
	})
	tuistate.Indicator.Set(tuistate.IndicatorState{})
	tuistate.View.Update(func(s *tuistate.ViewState) { s.PaneClosedMs = 0 })
	mem, hub, server := startTestServer(t)
	fake := newPoolFake()
	fake.useHub(hub)
	server.RegisterActions(fake)
	app := NewTUI(&Options{Dial: testDialer(mem)})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	app.subscribe(ctx)
	waitFor(t, "attach", func() bool { return app.sessionID() == "session-1" })

	h := rentest.Render(t, app, rentest.Size{Width: 80, Height: 20})
	defer h.Close()

	h.Key(ranch.KeyEsc)
	time.Sleep(50 * time.Millisecond)
	if got := fake.canceledSessions(); len(got) != 0 {
		t.Fatalf("canceled while idle = %v, want none", got)
	}

	start := (&protocol.Envelope{Channel: protocol.ChannelAgent, SessionID: app.sessionID(), Topic: protocol.TopicTurnStart}).Marshal(protocol.TurnEvent{Topic: protocol.TopicTurnStart, Text: "hi"})
	hub.Publish(&start)
	if !h.WaitText("Working") {
		t.Fatalf("screen = %q, want the active indicator while a turn runs", h.Text())
	}

	h.Key(ranch.KeyEsc)
	waitFor(t, "cancel sent", func() bool {
		sessions := fake.canceledSessions()
		return len(sessions) == 1 && sessions[0] == "session-1"
	})
}

func TestShouldCloseTheCompletionMenuOnEscapeWithoutCancellingTheTurn(t *testing.T) {
	previous := tuistate.Indicator.Get()
	previousCompletions := tuistate.Completions.Get()
	previousSessions := tuistate.Sessions.Get()
	previousView := tuistate.View.Get()
	t.Cleanup(func() {
		tuistate.Indicator.Set(previous)
		tuistate.Completions.Set(previousCompletions)
		tuistate.Sessions.Set(previousSessions)
		tuistate.View.Set(previousView)
	})
	tuistate.Indicator.Set(tuistate.IndicatorState{})
	mem, hub, server := startTestServer(t)
	fake := newPoolFake()
	fake.useHub(hub)
	server.RegisterActions(fake)
	app := NewTUI(&Options{Dial: testDialer(mem)})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	app.subscribe(ctx)
	waitFor(t, "attach", func() bool { return app.sessionID() == "session-1" })

	h := rentest.Render(t, app, rentest.Size{Width: 80, Height: 20})
	defer h.Close()

	start := (&protocol.Envelope{Channel: protocol.ChannelAgent, SessionID: app.sessionID(), Topic: protocol.TopicTurnStart}).Marshal(protocol.TurnEvent{Topic: protocol.TopicTurnStart, Text: "hi"})
	hub.Publish(&start)
	if !h.WaitText("Working") {
		t.Fatalf("screen = %q, want the active indicator while a turn runs", h.Text())
	}
	h.Type("/n")
	if !h.WaitText("start a new agent") {
		t.Fatalf("screen = %q, want the completion menu open", h.Text())
	}
	if !tuistate.Indicator.Get().Active {
		t.Fatal("indicator inactive before Esc")
	}

	if !tuistate.View.Get().PaneOpen {
		t.Fatal("PaneOpen = false while the completion menu is open, want true")
	}
	// Even called directly, cancelTurn must refuse while the pane is open:
	// the guard lives at the send site, not only in the keybind ordering.
	app.cancelTurn()
	time.Sleep(300 * time.Millisecond)
	if got := fake.canceledSessions(); len(got) != 0 {
		t.Fatalf("cancelTurn while the pane was open sent a cancel: %v", got)
	}

	h.Key(ranch.KeyEsc)
	if tuistate.View.Get().PaneOpen {
		t.Fatal("PaneOpen = true after Esc closed the menu, want false")
	}
	// A Kitty terminal reports a held Esc as KeyRepeat; the repeat must not
	// fall through to turn-cancel now that the menu is closed.
	// rentest encodes an unmodified key as a press, so drive the repeat
	// through handleKey, which is where the repeat guard lives.
	if !app.handleKey(ranch.Key{Code: ranch.KeyEsc, Kind: ranch.KeyRepeat}) {
		t.Fatal("Esc repeat was not consumed")
	}
	// A legacy terminal reports a held Esc as a second press, not KeyRepeat.
	// Within the grace window after the pane closed, that press is still the
	// same Esc and must not cancel.
	// rentest settle takes seconds here, past any real grace window, so
	// stamp the close as now to exercise the grace logic itself.
	tuistate.View.Update(func(s *tuistate.ViewState) { s.PaneClosedMs = time.Now().UnixMilli() })
	if !app.handleKey(ranch.Key{Code: ranch.KeyEsc}) {
		t.Fatal("second Esc press within the grace window was not consumed")
	}
	time.Sleep(300 * time.Millisecond)
	if got := fake.canceledSessions(); len(got) != 0 {
		t.Fatalf("Esc that closed the menu also canceled the turn: %v", got)
	}

	// With the pane closed, Esc cancels the turn as before.
	tuistate.View.Update(func(s *tuistate.ViewState) { s.PaneClosedMs = 0 })
	h.Key(ranch.KeyEsc)
	waitFor(t, "cancel sent after pane closed", func() bool {
		return len(fake.canceledSessions()) == 1
	})
	if strings.Contains(h.Text(), "start a new agent") {
		t.Fatalf("screen = %q, want the menu closed after Esc", h.Text())
	}
}

func TestShouldClearTheDraftOnCtrlCInsteadOfQuitting(t *testing.T) {
	app := NewTUI(&Options{})
	app.Composer.Replace(0, 0, "hello")

	if !app.handleKey(ranch.Key{Code: ranch.KeyC, Mods: ranch.ModCtrl}) {
		t.Fatal("Ctrl+C with a draft = unhandled, want the clear binding")
	}
	if got := app.Composer.Draft(); got != "" {
		t.Fatalf("draft = %q, want empty after Ctrl+C", got)
	}
}

func TestShouldClearTheInputOnCtrlCWhileATurnRuns(t *testing.T) {
	previous := tuistate.Indicator.Get()
	t.Cleanup(func() { tuistate.Indicator.Set(previous) })
	tuistate.Indicator.Set(tuistate.IndicatorState{Active: true})

	app := NewTUI(&Options{})
	app.Composer.Replace(0, 0, "draft text")

	if !app.handleKey(ranch.Key{Code: ranch.KeyC, Mods: ranch.ModCtrl}) {
		t.Fatal("Ctrl+C with a draft = unhandled, want the clear binding")
	}
	if got := app.Composer.Draft(); got != "" {
		t.Fatalf("draft = %q, want empty", got)
	}
	if !tuistate.Indicator.Get().Active {
		t.Fatal("indicator stopped, want Ctrl+C with a draft to leave the turn alone")
	}
}
