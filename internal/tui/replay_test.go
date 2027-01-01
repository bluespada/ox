package tui

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/bluespada/ox/internal/protocol"
	"github.com/bluespada/ox/internal/transport"
	"github.com/bluespada/ox/internal/tui/components/threads"
	tuistate "github.com/bluespada/ox/internal/tui/state"
)

type replayActions struct {
	hub        *transport.Hub
	transcript []protocol.TranscriptItem
	selection  protocol.ModelPayload
	turn       *protocol.TurnStatus
	compaction *protocol.CompactionStatus
	queue      []string
	cwd        string
}

func (a *replayActions) SubmitInput(context.Context, string, string) (uint64, error) {
	return 1, nil
}

func (a *replayActions) NewAgent(_ context.Context, _, _, cwd string, _, _ bool) (protocol.AgentRef, error) {
	a.cwd = cwd
	return protocol.AgentRef{
		SessionID: "session-1",
		Seq:       a.hub.Seq(protocol.ChannelAgent),
		Model:     a.selection.Model,
		Effort:    a.selection.Effort,
	}, nil
}

func (a *replayActions) Transcript(context.Context, string) (protocol.TranscriptView, error) {
	return protocol.TranscriptView{
		Items:      a.transcript,
		Turn:       a.turn,
		Compaction: a.compaction,
		Queue:      a.queue,
	}, nil
}

func (a *replayActions) Reload(context.Context) (int, error) {
	return 0, nil
}

func (a *replayActions) Skills(context.Context, string) ([]protocol.Skill, error) {
	return nil, nil
}

func (a *replayActions) Mentions(context.Context, string, string, int) ([]protocol.MentionFile, error) {
	return nil, nil
}

func (a *replayActions) SetModel(context.Context, string, string, string) (protocol.ModelPayload, error) {
	return protocol.ModelPayload{}, nil
}

func (a *replayActions) Models(context.Context, string, string) ([]protocol.ModelInfo, error) {
	return nil, nil
}

func (a *replayActions) Cancel(context.Context, string) error {
	return nil
}

func (a *replayActions) Spawn(context.Context, string, bool, string) (protocol.AgentRef, error) {
	return protocol.AgentRef{}, nil
}

func (a *replayActions) CloseAgent(context.Context, string) error {
	return nil
}

func (a *replayActions) Compact(context.Context, string, string) (protocol.CompactionPayload, error) {
	return protocol.CompactionPayload{}, nil
}

func (a *replayActions) DrainQueue(context.Context, string) (string, error) {
	return "", nil
}

func (a *replayActions) Sessions(context.Context, string) ([]protocol.SessionSummary, error) {
	return nil, nil
}

func (a *replayActions) MCP(context.Context, string) ([]protocol.MCPServerSummary, error) {
	return nil, nil
}

func (a *replayActions) MCPAction(context.Context, string, string, string, string, bool) error {
	return nil
}
func (a *replayActions) MCPActionToken(context.Context, string, string, string, string, string, bool) error {
	return nil
}
func (a *replayActions) MCPAdd(context.Context, string, protocol.MCPAddSpec) error { return nil }

func TestShouldReplayTranscriptWithoutRepeatingEarlierEvents(t *testing.T) {
	mem, hub, server := startTestServer(t)
	server.RegisterActions(&replayActions{hub: hub, transcript: []protocol.TranscriptItem{
		{Kind: protocol.TranscriptUser, Text: "old prompt"},
		{Kind: protocol.TranscriptReasoning, Text: "old thought"},
		{Kind: protocol.TranscriptAssistant, Text: "old answer"},
	}})
	stale := protocol.Envelope{Channel: protocol.ChannelAgent, SessionID: "session-1", Topic: protocol.TopicTextDelta}
	staleEvent := stale.Marshal(protocol.TurnEvent{Topic: protocol.TopicTextDelta, Text: " stale"})
	hub.Publish(&staleEvent)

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
	app.subscribe(ctx)

	fresh := protocol.Envelope{Channel: protocol.ChannelAgent, SessionID: "session-1", Topic: protocol.TopicTextDelta}
	freshEvent := fresh.Marshal(protocol.TurnEvent{Topic: protocol.TopicTextDelta, Text: " fresh"})
	hub.Publish(&freshEvent)
	waitFor(t, "fresh delta", func() bool { return strings.Contains(transcriptText(app), "fresh") })

	want := []threads.Item{
		{Kind: threads.KindUser, Text: "old prompt"},
		{Kind: threads.KindReasoning, Text: "old thought"},
		{Kind: threads.KindAssistant, Text: "old answer fresh"},
	}
	if got := app.Threads.Snapshot(); !reflect.DeepEqual(got, want) {
		t.Fatalf("transcript = %+v, want %+v", got, want)
	}
}

func TestShouldSendClientCWDWhenAcquiringAgent(t *testing.T) {
	previous := tuistate.UI.Get()
	t.Cleanup(func() { tuistate.UI.Set(previous) })
	tuistate.UI.Set(tuistate.UIState{CWD: "/home/me/project"})
	mem, hub, server := startTestServer(t)
	actions := &replayActions{hub: hub}
	server.RegisterActions(actions)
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

	// replayActions has no lock; the RPC completed synchronously and no other
	// goroutine touches the field.
	if actions.cwd != "/home/me/project" {
		t.Fatalf("server saw cwd = %q, want client launch cwd /home/me/project", actions.cwd)
	}
}
