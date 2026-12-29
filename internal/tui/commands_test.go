package tui

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/bluespada/ox/internal/protocol"
	"github.com/bluespada/ox/internal/tui/components/threads"
	tuistate "github.com/bluespada/ox/internal/tui/state"
)

func TestShouldClearTheTurnIndicatorWhenANewSessionStarts(t *testing.T) {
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

	start := (&protocol.Envelope{Channel: protocol.ChannelAgent, SessionID: app.sessionID(), Topic: protocol.TopicTurnStart}).Marshal(protocol.TurnEvent{Topic: protocol.TopicTurnStart, Text: "hi"})
	hub.Publish(&start)
	usage := (&protocol.Envelope{Channel: protocol.ChannelAgent, SessionID: app.sessionID(), Topic: protocol.TopicUsage}).Marshal(protocol.TurnEvent{
		Topic:      protocol.TopicUsage,
		UsageState: &protocol.UsageState{Turn: protocol.Usage{Input: 1200, Output: 340}},
	})
	hub.Publish(&usage)
	waitFor(t, "active usage", func() bool { return tuistate.Usage.Get().Turn.Input == 1200 })

	app.submit("/new")
	waitFor(t, "new session", func() bool { return app.sessionID() == "session-2" })
	if state := tuistate.Usage.Get(); tuistate.Indicator.Get().Active || state.Turn.Input != 0 || state.Turn.Output != 0 {
		t.Fatalf("usage after /new = %+v, want cleared", state)
	}
}

func TestShouldRunNewCommandLocally(t *testing.T) {
	mem, hub, server := startTestServer(t)
	fake := newPoolFake()
	fake.useHub(hub)
	server.RegisterActions(fake)
	app := NewTUI(&Options{Dial: testDialer(mem)})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	app.subscribe(ctx)
	waitFor(t, "attach", func() bool { return app.sessionID() == "session-1" })
	app.Threads.Append(threads.Item{Kind: threads.KindUser, Text: "old"})

	app.submit("/new")
	waitFor(t, "new session", func() bool { return app.sessionID() == "session-2" })
	waitFor(t, "cleared transcript", func() bool { return len(app.Threads.Snapshot()) == 0 })
	if accepted := fake.acceptedInput(); len(accepted) != 0 {
		t.Fatalf("accepted input = %v, want the command kept out of the agent input", accepted)
	}
}

func TestShouldQuitLocallyWhenTheClientIsDisconnected(t *testing.T) {
	mem, _, _ := startTestServer(t)
	app := NewTUI(&Options{Dial: testDialer(mem)})
	app.Threads.Append(threads.Item{Kind: threads.KindUser, Text: "old"})
	app.submit("/quit")
	time.Sleep(50 * time.Millisecond)
	items := app.Threads.Snapshot()
	if len(items) != 1 || items[0].Text != "old" {
		t.Fatalf("transcript = %+v, want only the old row without a disconnect error", items)
	}
}

func TestShouldKeepCommandsOutOfTheAgentInput(t *testing.T) {
	mem, hub, server := startTestServer(t)
	fake := newPoolFake()
	fake.useHub(hub)
	server.RegisterActions(fake)
	app := NewTUI(&Options{Dial: testDialer(mem)})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	app.subscribe(ctx)
	waitFor(t, "attach", func() bool { return app.sessionID() == "session-1" })

	app.submit("/new harder")
	waitFor(t, "new session", func() bool { return app.sessionID() == "session-2" })
	if accepted := fake.acceptedInput(); len(accepted) != 0 {
		t.Fatalf("accepted input = %v, want the command not sent to the agent", accepted)
	}
}

func TestShouldReloadThroughTheServerWithoutTouchingAgentInput(t *testing.T) {
	mem, hub, server := startTestServer(t)
	fake := newPoolFake()
	fake.useHub(hub)
	server.RegisterActions(fake)
	app := NewTUI(&Options{Dial: testDialer(mem)})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	app.subscribe(ctx)
	waitFor(t, "attach", func() bool { return app.sessionID() == "session-1" })

	app.submit("/reload")
	waitFor(t, "reload", func() bool { return fake.reloadCount() == 1 })
	if accepted := fake.acceptedInput(); len(accepted) != 0 {
		t.Fatalf("accepted input = %v, want the command not sent to the agent", accepted)
	}
}

func TestShouldChangeModelAndEffortThroughTheSetModelAction(t *testing.T) {
	previous := tuistate.UI.Get()
	t.Cleanup(func() { tuistate.UI.Set(previous) })
	mem, hub, server := startTestServer(t)
	fake := newPoolFake()
	fake.useHub(hub)
	server.RegisterActions(fake)
	app := NewTUI(&Options{Dial: testDialer(mem)})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	app.subscribe(ctx)
	waitFor(t, "attach", func() bool { return app.sessionID() == "session-1" })

	app.submit("/model openai/gpt")
	waitFor(t, "model set", func() bool { return fake.modelSelection().Model == "openai/gpt" })
	app.submit("/effort high")
	waitFor(t, "effort set", func() bool { return fake.modelSelection().Effort == "high" })
	if got := fake.modelSelection(); got.Model != "openai/gpt" || got.Effort != "high" {
		t.Fatalf("selection = %+v, want openai/gpt high", got)
	}
	if accepted := fake.acceptedInput(); len(accepted) != 0 {
		t.Fatalf("accepted input = %v, want the commands kept out of the agent input", accepted)
	}
	if ui := tuistate.UI.Get(); ui.Model != "openai/gpt" || ui.Effort != "high" {
		t.Fatalf("displayed selection = %+v, want the server reply applied", ui)
	}
}

func TestShouldSendTheScreenSelectionWhenNewSessionStarts(t *testing.T) {
	previous := tuistate.UI.Get()
	t.Cleanup(func() { tuistate.UI.Set(previous) })
	tuistate.UI.Set(tuistate.UIState{Model: "openai/gpt", Effort: "high"})
	mem, hub, server := startTestServer(t)
	fake := newPoolFake()
	fake.useHub(hub)
	server.RegisterActions(fake)
	app := NewTUI(&Options{Dial: testDialer(mem)})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	app.subscribe(ctx)
	waitFor(t, "attach", func() bool { return app.sessionID() == "session-1" })

	app.submit("/new")

	waitFor(t, "new session selection", func() bool {
		calls := fake.setModels()
		return len(calls) == 1 && calls[0].SessionID == "session-2"
	})
	if got := fake.setModels()[0]; got.Model != "openai/gpt" || got.Effort != "high" {
		t.Fatalf("SetModel() = %+v, want openai/gpt high on session-2", got)
	}
	if ui := tuistate.UI.Get(); ui.Model != "openai/gpt" || ui.Effort != "high" {
		t.Fatalf("displayed selection = %+v, want the screen selection kept", ui)
	}
}

func TestShouldKeepTheScreenSelectionWhenNewSessionSetModelFails(t *testing.T) {
	previous := tuistate.UI.Get()
	t.Cleanup(func() { tuistate.UI.Set(previous) })
	tuistate.UI.Set(tuistate.UIState{Model: "openai/gpt", Effort: "high"})
	mem, hub, server := startTestServer(t)
	fake := newPoolFake()
	fake.useHub(hub)
	fake.setModelErr = errors.New("app: unknown model")
	server.RegisterActions(fake)
	app := NewTUI(&Options{Dial: testDialer(mem)})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	app.subscribe(ctx)
	waitFor(t, "attach", func() bool { return app.sessionID() == "session-1" })

	app.submit("/new")

	waitFor(t, "new session error", func() bool {
		return transcriptText(app) == "rpc error: code = Unknown desc = app: unknown model"
	})
	if ui := tuistate.UI.Get(); ui.Model != "openai/gpt" || ui.Effort != "high" {
		t.Fatalf("displayed selection = %+v, want the screen selection unchanged", ui)
	}
}

func TestShouldSkipSetModelWhenTheScreenHasNoSelection(t *testing.T) {
	previous := tuistate.UI.Get()
	t.Cleanup(func() { tuistate.UI.Set(previous) })
	tuistate.UI.Set(tuistate.UIState{})
	mem, hub, server := startTestServer(t)
	fake := newPoolFake()
	fake.useHub(hub)
	fake.setModelErr = errors.New("app: no model selected")
	server.RegisterActions(fake)
	app := NewTUI(&Options{Dial: testDialer(mem)})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	app.subscribe(ctx)
	waitFor(t, "attach", func() bool { return app.sessionID() == "session-1" })

	app.submit("/new")

	waitFor(t, "new session", func() bool { return app.sessionID() == "session-2" })
	waitFor(t, "transcript cleared", func() bool { return len(app.Threads.Snapshot()) == 0 })
	if ui := tuistate.UI.Get(); ui.Model != "" || ui.Effort != "" {
		t.Fatalf("displayed selection = %+v, want empty", ui)
	}
}

func TestShouldShowTheServerResolvedSelectionWhenNewSessionAnswersEffort(t *testing.T) {
	previous := tuistate.UI.Get()
	t.Cleanup(func() { tuistate.UI.Set(previous) })
	tuistate.UI.Set(tuistate.UIState{Model: "openai/gpt"})
	mem, hub, server := startTestServer(t)
	fake := newPoolFake()
	fake.useHub(hub)
	fake.setModelResolved = protocol.ModelPayload{Model: "openai/gpt", Effort: "high"}
	server.RegisterActions(fake)
	app := NewTUI(&Options{Dial: testDialer(mem)})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	app.subscribe(ctx)
	waitFor(t, "attach", func() bool { return app.sessionID() == "session-1" })

	app.submit("/new")

	waitFor(t, "resolved selection shown", func() bool { return tuistate.UI.Get().Effort == "high" })
	if ui := tuistate.UI.Get(); ui.Model != "openai/gpt" || ui.Effort != "high" {
		t.Fatalf("displayed selection = %+v, want openai/gpt high", ui)
	}
	if got := fake.setModels(); len(got) != 1 || got[0].Model != "openai/gpt" || got[0].Effort != "" {
		t.Fatalf("SetModel() = %+v, want openai/gpt with the empty effort", got)
	}
}

func TestShouldSendOnlyTheEffortWhenTheScreenHasNoModel(t *testing.T) {
	previous := tuistate.UI.Get()
	t.Cleanup(func() { tuistate.UI.Set(previous) })
	tuistate.UI.Set(tuistate.UIState{Effort: "high"})
	mem, hub, server := startTestServer(t)
	fake := newPoolFake()
	fake.useHub(hub)
	server.RegisterActions(fake)
	app := NewTUI(&Options{Dial: testDialer(mem)})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	app.subscribe(ctx)
	waitFor(t, "attach", func() bool { return app.sessionID() == "session-1" })

	app.submit("/new")

	waitFor(t, "new session selection", func() bool {
		calls := fake.setModels()
		return len(calls) == 1 && calls[0].SessionID == "session-2"
	})
	if got := fake.setModels()[0]; got.Model != "" || got.Effort != "high" {
		t.Fatalf("SetModel() = %+v, want the empty model with effort high", got)
	}
}

func TestShouldSendCLISelectionOnceThroughSetModel(t *testing.T) {
	previous := tuistate.UI.Get()
	t.Cleanup(func() { tuistate.UI.Set(previous) })
	mem, hub, server := startTestServer(t)
	fake := newPoolFake()
	fake.useHub(hub)
	server.RegisterActions(fake)
	app := NewTUI(&Options{Dial: testDialer(mem), Model: "openai/gpt", Effort: "high"})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	app.subscribe(ctx)
	waitFor(t, "attach", func() bool { return app.sessionID() == "session-1" })
	waitFor(t, "initial selection", func() bool {
		got := fake.modelSelection()
		return got.Model == "openai/gpt" && got.Effort == "high"
	})
}
