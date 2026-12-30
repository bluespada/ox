package tui

import (
	"context"
	"testing"
	"time"

	"github.com/bluespada/ranch"

	"github.com/bluespada/ox/internal/protocol"
	"github.com/bluespada/ox/internal/tui/components/threads"
	tuistate "github.com/bluespada/ox/internal/tui/state"
)

func resetQueue(t *testing.T) {
	t.Helper()
	previous := tuistate.Queue.Get()
	t.Cleanup(func() { tuistate.Queue.Set(previous) })
	tuistate.Queue.Set(tuistate.QueueState{})
}

func TestShouldShowQueuedPromptsWhenAQueueStateEventArrives(t *testing.T) {
	resetQueue(t)
	app := NewTUI(&Options{})
	env := protocol.Envelope{Channel: protocol.ChannelAgent, Topic: protocol.TopicQueueState}
	ev := env.Marshal(protocol.TurnEvent{
		Topic: protocol.TopicQueueState,
		Queue: &protocol.QueuePayload{Items: []string{"second", "third"}},
	})
	app.handleEnvelope(&ev)

	got := tuistate.Queue.Get().Items
	if len(got) != 2 || got[0] != "second" || got[1] != "third" {
		t.Fatalf("queue = %v, want [second third]", got)
	}
}

func TestShouldClearQueueWhenLatestQueueStateIsEmpty(t *testing.T) {
	resetQueue(t)
	tuistate.Queue.Set(tuistate.QueueState{Items: []string{"second"}})
	app := NewTUI(&Options{})

	app.handleEnvelope(&protocol.Envelope{
		Channel: protocol.ChannelAgent,
		Topic:   protocol.TopicQueueState,
		Payload: []byte(`{"queue":{"items":[]}}`),
	})

	if got := tuistate.Queue.Get().Items; len(got) != 0 {
		t.Fatalf("queue = %v, want empty after the drained snapshot", got)
	}
}

func TestShouldRestoreQueueWhenReplayingTranscript(t *testing.T) {
	resetQueue(t)
	mem, hub, server := startTestServer(t)
	server.RegisterActions(&replayActions{hub: hub, queue: []string{"second", "third"}})
	app := NewTUI(&Options{Dial: testDialer(mem)})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	client, err := app.dial(ctx)
	if err != nil {
		t.Fatal(err)
	}
	app.setClient(client)
	if err := app.acquireAgent(ctx); err != nil {
		t.Fatalf("acquireAgent() error = %v", err)
	}

	if err := app.replay(ctx); err != nil {
		t.Fatalf("replay() error = %v", err)
	}

	got := tuistate.Queue.Get().Items
	if len(got) != 2 || got[0] != "second" || got[1] != "third" {
		t.Fatalf("queue = %v, want the replayed pending prompts", got)
	}
}

func TestShouldRestoreCompactionIndicatorWhenReplayReportsRunningCompaction(t *testing.T) {
	previous := tuistate.Indicator.Get()
	t.Cleanup(func() { tuistate.Indicator.Set(previous) })
	tuistate.Indicator.Set(tuistate.IndicatorState{})
	mem, hub, server := startTestServer(t)
	server.RegisterActions(&replayActions{
		hub: hub,
		compaction: &protocol.CompactionStatus{
			Reason:    "threshold",
			StartedMs: 1700000000000,
		},
	})
	app := NewTUI(&Options{Dial: testDialer(mem)})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	client, err := app.dial(ctx)
	if err != nil {
		t.Fatal(err)
	}
	app.setClient(client)
	if err := app.acquireAgent(ctx); err != nil {
		t.Fatalf("acquireAgent() error = %v", err)
	}

	if err := app.replay(ctx); err != nil {
		t.Fatalf("replay() error = %v", err)
	}

	got := tuistate.Indicator.Get()
	want := tuistate.IndicatorState{
		Active:    true,
		Kind:      tuistate.IndicatorCompaction,
		Status:    "auto-compacting",
		StartedMs: 1700000000000,
	}
	if got != want {
		t.Fatalf("indicator = %+v, want %+v", got, want)
	}
}

func TestShouldKeepTheTurnIndicatorWhenAnAutoCompactionEndsInsideTheTurn(t *testing.T) {
	// Auto compaction no longer runs inside a turn, but a compaction end
	// event must never clear a turn's indicator even so: it only clears an
	// indicator a compaction owns.
	previous := tuistate.Indicator.Get()
	t.Cleanup(func() { tuistate.Indicator.Set(previous) })
	tuistate.Indicator.Set(tuistate.IndicatorState{Active: true, Status: protocol.StatusWorking, StartedMs: 123})
	app := NewTUI(&Options{})

	app.handleEnvelope(&protocol.Envelope{
		Channel: protocol.ChannelAgent,
		Topic:   protocol.TopicCompactionEnd,
		Payload: []byte(`{"reason":"threshold"}`),
	})

	if got := tuistate.Indicator.Get(); !got.Active || got.Status != protocol.StatusWorking {
		t.Fatalf("indicator = %+v, want the turn indicator untouched", got)
	}
}

func TestShouldAppendAUserRowWhenASteeredPromptIsDelivered(t *testing.T) {
	app := NewTUI(&Options{})

	envelope := (&protocol.Envelope{Channel: protocol.ChannelAgent, Topic: protocol.TopicUserMessage}).Marshal(protocol.TurnEvent{
		Topic: protocol.TopicUserMessage,
		Text:  "change course",
	})
	app.handleEnvelope(&envelope)

	rows := app.Threads.Snapshot()
	if len(rows) != 1 || rows[0].Kind != threads.KindUser || rows[0].Text != "change course" {
		t.Fatalf("rows = %+v, want one user row with the steered prompt", rows)
	}
}

type drainFake struct {
	poolFake
	drained string
}

func (f *drainFake) DrainQueue(context.Context, string) (string, error) {
	return f.drained, nil
}

func TestShouldDrainTheQueueIntoTheComposerOnCtrlDown(t *testing.T) {
	resetQueue(t)
	tuistate.Queue.Set(tuistate.QueueState{Items: []string{"second", "third"}})
	mem, hub, server := startTestServer(t)
	fake := &drainFake{drained: "second\nthird"}
	fake.useHub(hub)
	server.RegisterActions(fake)
	app := NewTUI(&Options{Dial: testDialer(mem)})
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	client, err := app.dial(ctx)
	if err != nil {
		t.Fatalf("dial() error = %v", err)
	}
	app.setClient(client)
	app.conn.Update(func(s *tuistate.ClientState) { s.Session = "session-1" })
	app.Composer.Replace(0, len(app.Composer.Draft()), "existing")

	if !app.handleCompletionKey(ranch.Key{Code: ranch.KeyDown, Mods: ranch.ModCtrl}) {
		t.Fatal("Ctrl+Down = unhandled, want the queue drained")
	}
	waitFor(t, "drained draft", func() bool { return app.Composer.Draft() == "second\nthird" })
}
