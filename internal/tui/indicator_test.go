package tui

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/bluespada/ranch/pkg/rentest"

	"github.com/bluespada/ox/internal/protocol"
	"github.com/bluespada/ox/internal/tui/components/indicators"
	tuistate "github.com/bluespada/ox/internal/tui/state"
)

func TestShouldTrackTurnIndicatorFromTurnEvents(t *testing.T) {
	previous := tuistate.Indicator.Get()
	t.Cleanup(func() { tuistate.Indicator.Set(previous) })
	tuistate.Indicator.Set(tuistate.IndicatorState{})
	app := NewTUI(Options{})

	send := func(topic protocol.Topic, payload protocol.TurnEvent) {
		t.Helper()
		envelope := protocol.Envelope{Channel: protocol.ChannelAgent, Topic: topic}
		marshaled := envelope.Marshal(payload)
		app.handleEnvelope(&marshaled)
	}

	send(protocol.TopicTurnStart, protocol.TurnEvent{Topic: protocol.TopicTurnStart, Text: "hi"})
	state := tuistate.Indicator.Get()
	if !state.Active || state.Status != tuistate.StatusWorking || state.StartedMs == 0 {
		t.Fatalf("state after turn start = %+v, want active working with a start time", state)
	}

	send(protocol.TopicReasoningDelta, protocol.TurnEvent{Topic: protocol.TopicReasoningDelta, Text: "think"})
	if got := tuistate.Indicator.Get().Status; got != tuistate.StatusReasoning {
		t.Fatalf("status after reasoning = %q, want %q", got, tuistate.StatusReasoning)
	}

	send(protocol.TopicToolCallStart, protocol.TurnEvent{
		Topic:     protocol.TopicToolCallStart,
		Name:      "codemode",
		Arguments: json.RawMessage(`{"code":"await grep()","status":"grep files"}`),
	})
	if got := tuistate.Indicator.Get().Status; got != "grep files" {
		t.Fatalf("status after tool start = %q, want the tool status", got)
	}

	send(protocol.TopicToolCallEnd, protocol.TurnEvent{Topic: protocol.TopicToolCallEnd, Name: "codemode"})
	if got := tuistate.Indicator.Get().Status; got != "grep files" {
		t.Fatalf("status after tool end = %q, want the tool status kept", got)
	}

	send(protocol.TopicTextDelta, protocol.TurnEvent{Topic: protocol.TopicTextDelta, Text: "hi"})
	if got := tuistate.Indicator.Get().Status; got != "grep files" {
		t.Fatalf("status after text delta = %q, want Working only at turn start", got)
	}

	send(protocol.TopicUsage, protocol.TurnEvent{
		Topic: protocol.TopicUsage,
		Usage: &protocol.Usage{Input: 1200, Output: 340},
	})
	if state := tuistate.Indicator.Get(); state.Input != 1200 || state.Output != 340 {
		t.Fatalf("state after usage = %+v, want input 1200 and output 340", state)
	}

	send(protocol.TopicTurnEnd, protocol.TurnEvent{Topic: protocol.TopicTurnEnd, DurationMs: 4000})
	if state := tuistate.Indicator.Get(); state.Active {
		t.Fatalf("state after turn end = %+v, want the indicator hidden", state)
	}
}

func TestShouldUseTheToolNameWhenCodemodeHasNoStatus(t *testing.T) {
	if got := toolStatus("codemode", json.RawMessage(`{"code":"1+1"}`)); got != "codemode" {
		t.Fatalf("toolStatus = %q, want codemode", got)
	}
	if got := toolStatus("", nil); got != tuistate.StatusWorking {
		t.Fatalf("toolStatus = %q, want working", got)
	}
}

func TestShouldKeepUpdatingUsageInTheMountedIndicator(t *testing.T) {
	previous := tuistate.Indicator.Get()
	t.Cleanup(func() { tuistate.Indicator.Set(previous) })
	tuistate.Indicator.Set(tuistate.IndicatorState{})
	app := NewTUI(Options{})
	send := func(topic protocol.Topic, payload protocol.TurnEvent) {
		t.Helper()
		envelope := protocol.Envelope{Channel: protocol.ChannelAgent, Topic: topic}
		marshaled := envelope.Marshal(payload)
		app.handleEnvelope(&marshaled)
	}
	send(protocol.TopicTurnStart, protocol.TurnEvent{Topic: protocol.TopicTurnStart, Text: "hi"})
	send(protocol.TopicUsage, protocol.TurnEvent{
		Topic:     protocol.TopicUsage,
		TurnUsage: &protocol.Usage{Input: 1200, Output: 340},
	})

	h := rentest.Render(t, app, rentest.Size{Width: 80, Height: 24})
	defer h.Close()
	if !h.WaitText("↑1.2k ↓340") {
		t.Fatalf("screen = %q, want the first usage counters", h.Text())
	}

	send(protocol.TopicUsage, protocol.TurnEvent{
		Topic:     protocol.TopicUsage,
		TurnUsage: &protocol.Usage{Input: 2000, Output: 500},
	})
	if !h.WaitText("↑2k ↓500") {
		t.Fatalf("screen = %q, want the updated usage counters", h.Text())
	}
}

func TestShouldKeepUsageCountersWhileTranscriptStreams(t *testing.T) {
	previous := tuistate.Indicator.Get()
	t.Cleanup(func() { tuistate.Indicator.Set(previous) })
	tuistate.Indicator.Set(tuistate.IndicatorState{})
	app := NewTUI(Options{})
	send := func(topic protocol.Topic, payload protocol.TurnEvent) {
		t.Helper()
		envelope := protocol.Envelope{Channel: protocol.ChannelAgent, SessionID: "session-1", Topic: topic}
		marshaled := envelope.Marshal(payload)
		app.handleEnvelope(&marshaled)
	}
	send(protocol.TopicTurnStart, protocol.TurnEvent{Topic: protocol.TopicTurnStart, Text: "hi"})
	h := rentest.Render(t, app, rentest.Size{Width: 80, Height: 24})
	defer h.Close()
	for i := 0; i < 30; i++ {
		send(protocol.TopicTextDelta, protocol.TurnEvent{Topic: protocol.TopicTextDelta, Text: "line\n"})
	}
	if !h.WaitText("line") {
		t.Fatalf("screen = %q, want streamed rows", h.Text())
	}
	send(protocol.TopicUsage, protocol.TurnEvent{
		Topic:     protocol.TopicUsage,
		TurnUsage: &protocol.Usage{Input: 1200, Output: 340},
	})
	if !h.WaitText("↑1.2k ↓340") {
		t.Fatalf("screen = %q, want the usage counters", h.Text())
	}
	for range 5 {
		h.Tick(50 * time.Millisecond)
	}
	if !strings.Contains(h.Text(), "↑1.2k ↓340") {
		t.Fatalf("screen = %q, want the counters kept across animation frames", h.Text())
	}
	tuistate.Indicator.Update(func(s *tuistate.IndicatorState) {
		s.StartedMs = time.Now().Add(-5 * time.Second).UnixMilli()
	})
	indicators.Tick()
	if !h.WaitText("↑1.2k ↓340 5s") {
		t.Fatalf("screen = %q, want counters kept across an elapsed tick", h.Text())
	}
	app.Composer.Replace(0, 0, "abc")
	if !h.WaitText("abc") || !strings.Contains(h.Text(), "↑1.2k ↓340") {
		t.Fatalf("screen = %q, want draft edit and the counters kept", h.Text())
	}
	send(protocol.TopicUsage, protocol.TurnEvent{
		Topic:     protocol.TopicUsage,
		TurnUsage: &protocol.Usage{Input: 2000, Output: 500},
	})
	if !h.WaitText("↑2k ↓500") {
		t.Fatalf("screen = %q, want updated usage counters", h.Text())
	}
	for range 5 {
		h.Tick(50 * time.Millisecond)
	}
	if !strings.Contains(h.Text(), "↑2k ↓500") {
		t.Fatalf("screen = %q, want the updated counters kept across animation frames", h.Text())
	}
}

func TestShouldResetTheMountedUsageCountersOnTheNextTurn(t *testing.T) {
	previous := tuistate.Indicator.Get()
	t.Cleanup(func() { tuistate.Indicator.Set(previous) })
	tuistate.Indicator.Set(tuistate.IndicatorState{})
	app := NewTUI(Options{})
	send := func(topic protocol.Topic, payload protocol.TurnEvent) {
		t.Helper()
		envelope := protocol.Envelope{Channel: protocol.ChannelAgent, Topic: topic}
		marshaled := envelope.Marshal(payload)
		app.handleEnvelope(&marshaled)
	}
	h := rentest.Render(t, app, rentest.Size{Width: 80, Height: 24})
	defer h.Close()

	send(protocol.TopicTurnStart, protocol.TurnEvent{Topic: protocol.TopicTurnStart, Text: "first"})
	send(protocol.TopicUsage, protocol.TurnEvent{
		Topic:     protocol.TopicUsage,
		TurnUsage: &protocol.Usage{Input: 1200, Output: 340},
	})
	if !h.WaitText("↑1.2k ↓340") {
		t.Fatalf("screen = %q, want the first turn usage", h.Text())
	}
	send(protocol.TopicTurnEnd, protocol.TurnEvent{Topic: protocol.TopicTurnEnd})
	send(protocol.TopicTurnStart, protocol.TurnEvent{Topic: protocol.TopicTurnStart, Text: "second"})
	if !h.WaitText("↑0 ↓0") {
		t.Fatalf("screen = %q, want the token counters reset at the new turn start", h.Text())
	}
	if strings.Contains(h.Text(), "↑1.2k") || strings.Contains(h.Text(), "↓340") {
		t.Fatalf("screen = %q, want no stale counters from the previous turn", h.Text())
	}
}

func TestShouldUpdateIndicatorUsageFromTheHub(t *testing.T) {
	mem, hub, server := startTestServer(t)
	fake := newPoolFake()
	fake.useHub(hub)
	server.RegisterActions(fake)
	previous := tuistate.Indicator.Get()
	t.Cleanup(func() { tuistate.Indicator.Set(previous) })
	tuistate.Indicator.Set(tuistate.IndicatorState{})
	app := NewTUI(Options{Dial: testDialer(mem)})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	app.subscribe(ctx)
	waitFor(t, "attach", func() bool { return app.sessionID() == "session-1" })
	start := (&protocol.Envelope{Channel: protocol.ChannelAgent, SessionID: app.sessionID(), Topic: protocol.TopicTurnStart}).Marshal(protocol.TurnEvent{Topic: protocol.TopicTurnStart, Text: "hi"})
	hub.Publish(&start)
	waitFor(t, "active", func() bool { return tuistate.Indicator.Get().Active })
	usage := (&protocol.Envelope{Channel: protocol.ChannelAgent, SessionID: app.sessionID(), Topic: protocol.TopicUsage}).Marshal(protocol.TurnEvent{
		Topic: protocol.TopicUsage,
		Usage: &protocol.Usage{Input: 1200, Output: 340},
	})
	hub.Publish(&usage)
	waitFor(t, "usage", func() bool {
		state := tuistate.Indicator.Get()
		return state.Input == 1200 && state.Output == 340
	})
	turnUsage := (&protocol.Envelope{Channel: protocol.ChannelAgent, SessionID: app.sessionID(), Topic: protocol.TopicUsage}).Marshal(protocol.TurnEvent{
		Topic:     protocol.TopicUsage,
		Usage:     &protocol.Usage{Input: 1200, Output: 340},
		TurnUsage: &protocol.Usage{Input: 5000, Output: 900},
	})
	hub.Publish(&turnUsage)
	waitFor(t, "turn usage total", func() bool {
		state := tuistate.Indicator.Get()
		return state.Input == 5000 && state.Output == 900
	})
}
