package tui

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/bluespada/ox/internal/protocol"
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
	waitFor(t, "attach", func() bool { return app.agent() == "agent-1" })
	start := (&protocol.Envelope{Channel: protocol.ChannelAgent, AgentID: app.agent(), Topic: protocol.TopicTurnStart}).Marshal(protocol.TurnEvent{Topic: protocol.TopicTurnStart, Text: "hi"})
	hub.Publish(&start)
	waitFor(t, "active", func() bool { return tuistate.Indicator.Get().Active })
	usage := (&protocol.Envelope{Channel: protocol.ChannelAgent, AgentID: app.agent(), Topic: protocol.TopicUsage}).Marshal(protocol.TurnEvent{
		Topic: protocol.TopicUsage,
		Usage: &protocol.Usage{Input: 1200, Output: 340},
	})
	hub.Publish(&usage)
	waitFor(t, "usage", func() bool {
		state := tuistate.Indicator.Get()
		return state.Input == 1200 && state.Output == 340
	})
	turnUsage := (&protocol.Envelope{Channel: protocol.ChannelAgent, AgentID: app.agent(), Topic: protocol.TopicUsage}).Marshal(protocol.TurnEvent{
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
