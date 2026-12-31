package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/bluespada/ox/internal/network"
	"github.com/bluespada/ox/internal/protocol"
	"github.com/bluespada/ox/internal/tui/components/indicators"
	tuistate "github.com/bluespada/ox/internal/tui/state"
)

func TestShouldShowReconnectIndicatorWhileDaemonDown(t *testing.T) {
	previous := tuistate.Indicator.Get()
	t.Cleanup(func() { tuistate.Indicator.Set(previous) })
	tuistate.Indicator.Set(tuistate.IndicatorState{})
	mem := network.NewMemory()
	t.Cleanup(mem.Close)
	fake := newPoolFake()
	hub1, server1 := startServerOn(t, mem, fake)
	fake.useHub(hub1)

	app := NewTUI(&Options{Dial: testDialer(mem), ResumeID: "session-1"})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	app.subscribe(ctx)
	waitFor(t, "attach", func() bool { return app.sessionID() == "session-1" })

	_ = server1.Close()
	hub1.Close()
	fake.restart()
	waitFor(t, "reconnect indicator", func() bool {
		state := tuistate.Indicator.Get()
		return state.Active && state.Kind == tuistate.IndicatorReconnect && state.Status == tuistate.StatusReconnect
	})
	if got := transcriptText(app); strings.Contains(got, "reconnect") || strings.Contains(got, "dial") {
		t.Fatalf("transcript = %q, want no reconnect notice row", got)
	}

	hub2, _ := startServerOn(t, mem, fake)
	fake.useHub(hub2)
	waitFor(t, "reattach clears indicator", func() bool {
		state := tuistate.Indicator.Get()
		return !state.Active && state.Kind == tuistate.IndicatorTurn
	})
	ev := protocol.Envelope{Channel: protocol.ChannelAgent, SessionID: "session-1", Topic: protocol.TopicTextDelta}
	fresh := ev.Marshal(protocol.TurnEvent{Topic: protocol.TopicTextDelta, Text: "back"})
	hub2.Publish(&fresh)
	waitFor(t, "delta after reconnect", func() bool { return strings.Contains(transcriptText(app), "back") })
}

func TestShouldKeepTurnIndicatorWhenStopReconnectCalled(t *testing.T) {
	previous := tuistate.Indicator.Get()
	t.Cleanup(func() { tuistate.Indicator.Set(previous) })
	tuistate.Indicator.Set(tuistate.IndicatorState{})
	indicators.Start()
	indicators.StopReconnect()
	state := tuistate.Indicator.Get()
	if !state.Active || state.Kind != tuistate.IndicatorTurn {
		t.Fatalf("state = %+v, want turn kept", state)
	}
	indicators.Reconnect()
	state = tuistate.Indicator.Get()
	if !state.Active || state.Kind != tuistate.IndicatorReconnect {
		t.Fatalf("state = %+v, want reconnect", state)
	}
	indicators.StopReconnect()
	state = tuistate.Indicator.Get()
	if state.Active {
		t.Fatalf("state = %+v, want cleared", state)
	}
}
