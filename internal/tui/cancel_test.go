package tui

import (
	"context"
	"testing"
	"time"

	"github.com/bluespada/ranch"
	"github.com/bluespada/ranch/pkg/rentest"

	"github.com/bluespada/ox/internal/protocol"
	tuistate "github.com/bluespada/ox/internal/tui/state"
)

func TestShouldCancelTheRunningTurnOnEscape(t *testing.T) {
	previous := tuistate.Indicator.Get()
	t.Cleanup(func() { tuistate.Indicator.Set(previous) })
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
