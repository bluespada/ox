package tui

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bluespada/ox/internal/network"
	"github.com/bluespada/ox/internal/protocol"
	"github.com/bluespada/ox/internal/transport"
	"github.com/bluespada/ox/internal/tui/components/threads"
)

func startTestServer(t *testing.T) (*network.Memory, *transport.Hub, *transport.Server) {
	t.Helper()
	mem := network.NewMemory()
	t.Cleanup(mem.Close)
	hub, server := startServerOn(t, mem, nil)
	return mem, hub, server
}

// startServerOn opens a fresh hub and server on addr "ox". A nil actions
// leaves the unary RPCs unregistered.
func startServerOn(t *testing.T, mem *network.Memory, actions transport.Actions) (*transport.Hub, *transport.Server) {
	t.Helper()
	listener, err := mem.Listen("ox")
	if err != nil {
		t.Fatal(err)
	}
	hub := transport.New()
	server, err := transport.NewServer(listener, hub)
	if err != nil {
		t.Fatal(err)
	}
	if actions != nil {
		server.RegisterActions(actions)
	}
	ctx, cancel := context.WithCancel(context.Background())
	go func() { _ = server.Serve(ctx) }()
	t.Cleanup(func() {
		cancel()
		_ = server.Close()
		hub.Close()
	})
	return hub, server
}

// poolFake mimics the daemon's agent pool across a restart: agents live in
// memory, sessions and their stored transcript survive a restart.
type poolFake struct {
	mu       sync.Mutex
	hub      *transport.Hub
	next     int
	latest   string
	agents   map[string]string // agent ID -> session ID
	rows     map[string][]protocol.TranscriptItem
	accepted []string
	reloads  int
	skills   []protocol.Skill
	mentions []protocol.MentionFile

	mentionResults map[string][]protocol.MentionFile

	mentionCalls int
	mentionQuery string
}

func newPoolFake() *poolFake {
	return &poolFake{agents: map[string]string{}, rows: map[string][]protocol.TranscriptItem{}}
}

func (f *poolFake) useHub(hub *transport.Hub) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.hub = hub
}

func (f *poolFake) restart() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.agents = map[string]string{}
}

func (f *poolFake) setRows(sessionID string, rows ...protocol.TranscriptItem) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.rows[sessionID] = rows
	f.latest = sessionID
}

func (f *poolFake) acceptedInput() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.accepted...)
}

func (f *poolFake) NewAgent(_ context.Context, parentID, sessionID string, resume, noSession bool) (protocol.AgentRef, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if resume {
		if sessionID == "" {
			sessionID = f.latest
		}
		for id, session := range f.agents {
			if session == sessionID {
				return protocol.AgentRef{ID: id, SessionID: session, Seq: f.hub.Seq(protocol.ChannelAgent)}, nil
			}
		}
	}
	f.next++
	id := fmt.Sprintf("agent-%d", f.next)
	f.agents[id] = sessionID
	return protocol.AgentRef{ID: id, SessionID: sessionID, Seq: f.hub.Seq(protocol.ChannelAgent)}, nil
}

func (f *poolFake) Transcript(_ context.Context, agentID string) ([]protocol.TranscriptItem, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	session, ok := f.agents[agentID]
	if !ok {
		return nil, errors.New("app: unknown agent " + agentID)
	}
	return append([]protocol.TranscriptItem(nil), f.rows[session]...), nil
}

func (f *poolFake) Skills(_ context.Context, agentID string) ([]protocol.Skill, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.agents[agentID]; !ok {
		return nil, errors.New("app: unknown agent " + agentID)
	}
	return append([]protocol.Skill(nil), f.skills...), nil
}

func (f *poolFake) Mentions(_ context.Context, agentID, query string, _ int) ([]protocol.MentionFile, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.agents[agentID]; !ok {
		return nil, errors.New("app: unknown agent " + agentID)
	}
	f.mentionCalls++
	f.mentionQuery = query
	if files, ok := f.mentionResults[query]; ok {
		return append([]protocol.MentionFile(nil), files...), nil
	}
	return append([]protocol.MentionFile(nil), f.mentions...), nil
}

func (f *poolFake) mentionState() (calls int, query string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.mentionCalls, f.mentionQuery
}

func (f *poolFake) Reload(_ context.Context) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reloads++
	return len(f.agents), nil
}

func (f *poolFake) reloadCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.reloads
}

func (f *poolFake) SubmitInput(_ context.Context, agentID, sessionID, text string) (uint64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.agents[agentID]; !ok {
		return 0, errors.New("app: unknown agent " + agentID)
	}
	f.accepted = append(f.accepted, agentID+":"+text)
	return 1, nil
}

func testDialer(mem *network.Memory) func(context.Context) (*transport.Client, error) {
	return func(ctx context.Context) (*transport.Client, error) {
		conn, err := mem.Dial(ctx, "ox")
		if err != nil {
			return nil, err
		}
		return transport.NewClient(conn), nil
	}
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func transcriptText(app *App) string {
	var b strings.Builder
	for _, item := range app.Threads.Snapshot() {
		b.WriteString(item.Text)
	}
	return b.String()
}

func TestShouldRenderUserTurnStartBroadcastOnEveryClient(t *testing.T) {
	mem, hub, server := startTestServer(t)
	fake := newPoolFake()
	fake.useHub(hub)
	server.RegisterActions(fake)
	left := NewTUI(Options{Dial: testDialer(mem), Resume: true})
	right := NewTUI(Options{Dial: testDialer(mem), Resume: true})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	left.subscribe(ctx)
	right.subscribe(ctx)
	waitFor(t, "left attach", func() bool { return left.agent() == "agent-1" })
	waitFor(t, "right attach", func() bool { return right.agent() == "agent-1" })

	ev := (&protocol.Envelope{Channel: protocol.ChannelAgent, AgentID: "agent-1", Topic: protocol.TopicTurnStart}).Marshal(protocol.TurnEvent{Topic: protocol.TopicTurnStart, Text: "hi halo"})
	hub.Publish(&ev)
	waitFor(t, "left user row", func() bool { return strings.Contains(transcriptText(left), "hi halo") })
	waitFor(t, "right user row", func() bool { return strings.Contains(transcriptText(right), "hi halo") })
}

func TestShouldReconnectAndResumeFromLastSequence(t *testing.T) {
	mem, hub, server := startTestServer(t)
	fake := newPoolFake()
	fake.useHub(hub)
	server.RegisterActions(fake)
	app := NewTUI(Options{Dial: testDialer(mem)})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	app.subscribe(ctx)
	waitFor(t, "attach", func() bool { return app.agent() != "" })

	ev := (&protocol.Envelope{Channel: protocol.ChannelAgent, AgentID: app.agent(), Topic: protocol.TopicTextDelta}).Marshal(protocol.TurnEvent{Topic: protocol.TopicTextDelta, Text: "first"})
	hub.Publish(&ev)
	waitFor(t, "first delta", func() bool { return strings.Contains(transcriptText(app), "first") })

	firstClient := app.currentClient()
	if firstClient == nil {
		t.Fatal("no client after subscribe")
	}
	_ = firstClient.Close()
	waitFor(t, "reconnect", func() bool {
		current := app.currentClient()
		return current != nil && current != firstClient
	})

	ev = (&protocol.Envelope{Channel: protocol.ChannelAgent, AgentID: app.agent(), Topic: protocol.TopicTextDelta}).Marshal(protocol.TurnEvent{Topic: protocol.TopicTextDelta, Text: " second"})
	hub.Publish(&ev)
	waitFor(t, "delta after reconnect", func() bool { return strings.Contains(transcriptText(app), "first second") })
}

func TestShouldReacquireSessionAfterDaemonRestart(t *testing.T) {
	mem := network.NewMemory()
	t.Cleanup(mem.Close)
	fake := newPoolFake()
	fake.setRows("session-1",
		protocol.TranscriptItem{Kind: protocol.TranscriptUser, Text: "old prompt"},
		protocol.TranscriptItem{Kind: protocol.TranscriptAssistant, Text: "old answer"},
	)
	hub1, server1 := startServerOn(t, mem, fake)
	fake.useHub(hub1)

	app := NewTUI(Options{Dial: testDialer(mem), Resume: true})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	app.subscribe(ctx)
	waitFor(t, "initial attach", func() bool {
		return app.agent() == "agent-1" && strings.Contains(transcriptText(app), "old answer")
	})

	_ = server1.Close()
	hub1.Close()
	fake.restart()
	hub2, _ := startServerOn(t, mem, fake)
	fake.useHub(hub2)

	waitFor(t, "reattach after restart", func() bool { return app.agent() == "agent-2" })

	want := []threads.Item{
		{Kind: threads.KindUser, Text: "old prompt"},
		{Kind: threads.KindAssistant, Text: "old answer"},
	}
	if got := app.Threads.Snapshot(); !reflect.DeepEqual(got, want) {
		t.Fatalf("transcript = %+v, want %+v", got, want)
	}

	ev := protocol.Envelope{Channel: protocol.ChannelAgent, AgentID: "agent-2", Topic: protocol.TopicTextDelta}
	fresh := ev.Marshal(protocol.TurnEvent{Topic: protocol.TopicTextDelta, Text: " fresh"})
	hub2.Publish(&fresh)
	waitFor(t, "fresh delta after restart", func() bool {
		return strings.Contains(transcriptText(app), "old answer fresh")
	})

	app.submit("after restart")
	waitFor(t, "submit accepted", func() bool {
		got := fake.acceptedInput()
		return len(got) == 1 && got[0] == "agent-2:after restart"
	})
}

func TestShouldReacquireAgentBeforeRetryingSubmit(t *testing.T) {
	mem := network.NewMemory()
	t.Cleanup(mem.Close)
	fake := newPoolFake()
	fake.setRows("session-1",
		protocol.TranscriptItem{Kind: protocol.TranscriptUser, Text: "old prompt"},
	)
	hub, _ := startServerOn(t, mem, fake)
	fake.useHub(hub)

	app := NewTUI(Options{Dial: testDialer(mem), Resume: true})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	app.subscribe(ctx)
	waitFor(t, "initial attach", func() bool { return app.agent() == "agent-1" })

	fake.restart()
	app.submit("hi again")
	waitFor(t, "submit retried on new agent", func() bool {
		got := fake.acceptedInput()
		return len(got) == 1 && got[0] == "agent-2:hi again"
	})
	if got := transcriptText(app); !strings.Contains(got, "old prompt") {
		t.Fatalf("transcript = %q, want replayed old prompt", got)
	}
}
