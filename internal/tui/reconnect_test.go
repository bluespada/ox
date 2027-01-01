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
	tuistate "github.com/bluespada/ox/internal/tui/state"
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

// poolFake mimics the daemon's agent pool across a restart: live agents live in
// memory keyed by session ID, and sessions and their stored transcript survive
// a restart.
type poolFake struct {
	mu       sync.Mutex
	hub      *transport.Hub
	next     int
	latest   string
	sessions map[string]bool
	rows     map[string][]protocol.TranscriptItem
	accepted []string
	reloads  int
	skills   []protocol.Skill
	mentions []protocol.MentionFile

	models     []protocol.ModelInfo
	modelQuery string
	selection  protocol.ModelPayload
	canceled   []string

	setModelCalls    []setModelCall
	setModelErr      error
	setModelResolved protocol.ModelPayload

	mentionResults map[string][]protocol.MentionFile

	mentionCalls int
	mentionQuery string

	sessionSummaries []protocol.SessionSummary
	sessionsCalls    int

	mcpServers   []protocol.MCPServerSummary
	mcpCalls     int
	mcpActions   []string
	mcpActionErr error

	skillsCalls int

	usage protocol.UsageState
}

func newPoolFake() *poolFake {
	return &poolFake{sessions: map[string]bool{}, rows: map[string][]protocol.TranscriptItem{}}
}

func (f *poolFake) useHub(hub *transport.Hub) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.hub = hub
}

func (f *poolFake) restart() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sessions = map[string]bool{}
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

func (f *poolFake) NewAgent(_ context.Context, parentID, sessionID, cwd string, resume, noSession bool) (protocol.AgentRef, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if resume && sessionID == "" {
		sessionID = f.latest
	}
	if sessionID == "" {
		f.next++
		sessionID = fmt.Sprintf("session-%d", f.next)
	} else if f.sessions[sessionID] {
		return protocol.AgentRef{SessionID: sessionID, Seq: f.hub.Seq(protocol.ChannelAgent)}, nil
	}
	f.sessions[sessionID] = true
	return protocol.AgentRef{SessionID: sessionID, Seq: f.hub.Seq(protocol.ChannelAgent)}, nil
}

func (f *poolFake) Transcript(_ context.Context, sessionID string) (protocol.TranscriptView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.sessions[sessionID] {
		return protocol.TranscriptView{}, errors.New("app: unknown session " + sessionID)
	}
	return protocol.TranscriptView{Items: append([]protocol.TranscriptItem(nil), f.rows[sessionID]...), Usage: f.usage}, nil
}

func (f *poolFake) Skills(_ context.Context, sessionID string) ([]protocol.Skill, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.skillsCalls++
	if !f.sessions[sessionID] {
		return nil, errors.New("app: unknown session " + sessionID)
	}
	return append([]protocol.Skill(nil), f.skills...), nil
}

func (f *poolFake) skillCallCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.skillsCalls
}

func (f *poolFake) Mentions(_ context.Context, sessionID, query string, _ int) ([]protocol.MentionFile, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.sessions[sessionID] {
		return nil, errors.New("app: unknown session " + sessionID)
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
	return len(f.sessions), nil
}

func (f *poolFake) SetModel(_ context.Context, sessionID, model, effort string) (protocol.ModelPayload, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.sessions[sessionID] {
		return protocol.ModelPayload{}, errors.New("app: unknown session " + sessionID)
	}
	f.setModelCalls = append(f.setModelCalls, setModelCall{SessionID: sessionID, Model: model, Effort: effort})
	if f.setModelErr != nil {
		return protocol.ModelPayload{}, f.setModelErr
	}
	f.selection = protocol.ModelPayload{Model: model, Effort: effort}
	if f.setModelResolved.Model != "" {
		f.selection = f.setModelResolved
	}
	return f.selection, nil
}

type setModelCall struct {
	SessionID string
	Model     string
	Effort    string
}

func (f *poolFake) setModels() []setModelCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]setModelCall(nil), f.setModelCalls...)
}

func (f *poolFake) Models(_ context.Context, sessionID, model string) ([]protocol.ModelInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.modelQuery = model
	if !f.sessions[sessionID] {
		return nil, errors.New("app: unknown session " + sessionID)
	}
	if model == "" {
		return append([]protocol.ModelInfo(nil), f.models...), nil
	}
	for _, info := range f.models {
		if info.Ref == model {
			return []protocol.ModelInfo{info}, nil
		}
	}
	return nil, errors.New("app: model not found")
}

func (f *poolFake) Spawn(_ context.Context, parentSessionID string, ephemeral bool, _ string) (protocol.AgentRef, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.sessions[parentSessionID] {
		return protocol.AgentRef{}, errors.New("app: unknown parent session " + parentSessionID)
	}
	f.next++
	sessionID := fmt.Sprintf("session-%d", f.next)
	if !ephemeral {
		f.sessions[sessionID] = true
	}
	return protocol.AgentRef{SessionID: sessionID, Seq: f.hub.Seq(protocol.ChannelAgent)}, nil
}

func (f *poolFake) Compact(_ context.Context, _, _ string) (protocol.CompactionPayload, error) {
	return protocol.CompactionPayload{}, nil
}

func (f *poolFake) DrainQueue(_ context.Context, _ string) (string, error) {
	return "", nil
}

func (f *poolFake) Sessions(_ context.Context, _ string) ([]protocol.SessionSummary, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sessionsCalls++
	return append([]protocol.SessionSummary(nil), f.sessionSummaries...), nil
}

func (f *poolFake) MCP(_ context.Context, _ string) ([]protocol.MCPServerSummary, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.mcpCalls++
	return append([]protocol.MCPServerSummary(nil), f.mcpServers...), f.mcpActionErr
}

func (f *poolFake) MCPAction(_ context.Context, _, server, action, tool string, enabled bool) error {
	return f.MCPActionToken(context.Background(), "", server, action, tool, "", enabled)
}
func (f *poolFake) MCPActionToken(_ context.Context, _, server, action, tool, token string, enabled bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if token != "" {
		f.mcpActions = append(f.mcpActions, server+" "+action+" "+tool+" "+boolStr(enabled)+" "+token)
	} else {
		f.mcpActions = append(f.mcpActions, server+" "+action+" "+tool+" "+boolStr(enabled))
	}
	return f.mcpActionErr
}
func (f *poolFake) MCPAdd(_ context.Context, _ string, spec protocol.MCPAddSpec) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.mcpActions = append(f.mcpActions, "add "+spec.Name+" "+spec.URL+" "+spec.Command)
	return f.mcpActionErr
}

func (f *poolFake) mcpActionList() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.mcpActions...)
}

func (f *poolFake) mcpCallCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.mcpCalls
}

func boolStr(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

func (f *poolFake) CloseAgent(_ context.Context, sessionID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.sessions, sessionID)
	return nil
}

func (f *poolFake) Cancel(_ context.Context, sessionID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.sessions[sessionID] {
		return errors.New("app: unknown session " + sessionID)
	}
	f.canceled = append(f.canceled, sessionID)
	return nil
}

func (f *poolFake) canceledSessions() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.canceled...)
}

func (f *poolFake) modelsQuery() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.modelQuery
}

func (f *poolFake) modelSelection() protocol.ModelPayload {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.selection
}

func (f *poolFake) reloadCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.reloads
}

func (f *poolFake) SubmitInput(_ context.Context, sessionID, text string) (uint64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.sessions[sessionID] {
		return 0, errors.New("app: unknown session " + sessionID)
	}
	f.accepted = append(f.accepted, sessionID+":"+text)
	return 1, nil
}

func (f *poolFake) live(sessionID string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.sessions[sessionID]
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
	left := NewTUI(&Options{Dial: testDialer(mem), ResumeID: "session-1"})
	right := NewTUI(&Options{Dial: testDialer(mem), ResumeID: "session-1"})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	left.subscribe(ctx)
	right.subscribe(ctx)
	waitFor(t, "left attach", func() bool { return left.sessionID() == "session-1" })
	waitFor(t, "right attach", func() bool { return right.sessionID() == "session-1" })

	ev := (&protocol.Envelope{Channel: protocol.ChannelAgent, SessionID: "session-1", Topic: protocol.TopicTurnStart}).Marshal(protocol.TurnEvent{Topic: protocol.TopicTurnStart, Text: "hi halo"})
	hub.Publish(&ev)
	waitFor(t, "left user row", func() bool { return strings.Contains(transcriptText(left), "hi halo") })
	waitFor(t, "right user row", func() bool { return strings.Contains(transcriptText(right), "hi halo") })
}

func TestShouldReconnectAndResumeFromLastSequence(t *testing.T) {
	mem, hub, server := startTestServer(t)
	fake := newPoolFake()
	fake.useHub(hub)
	server.RegisterActions(fake)
	app := NewTUI(&Options{Dial: testDialer(mem)})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	app.subscribe(ctx)
	waitFor(t, "attach", func() bool { return app.sessionID() != "" })

	ev := (&protocol.Envelope{Channel: protocol.ChannelAgent, SessionID: app.sessionID(), Topic: protocol.TopicTextDelta}).Marshal(protocol.TurnEvent{Topic: protocol.TopicTextDelta, Text: "first"})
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

	ev = (&protocol.Envelope{Channel: protocol.ChannelAgent, SessionID: app.sessionID(), Topic: protocol.TopicTextDelta}).Marshal(protocol.TurnEvent{Topic: protocol.TopicTextDelta, Text: " second"})
	hub.Publish(&ev)
	waitFor(t, "delta after reconnect", func() bool { return strings.Contains(transcriptText(app), "first second") })
}

func TestShouldClearTheTurnIndicatorWhenTheAgentIsReacquired(t *testing.T) {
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

	start := (&protocol.Envelope{Channel: protocol.ChannelAgent, SessionID: app.sessionID(), Topic: protocol.TopicTurnStart}).Marshal(protocol.TurnEvent{Topic: protocol.TopicTurnStart, Text: "hi"})
	hub1.Publish(&start)
	usage := (&protocol.Envelope{Channel: protocol.ChannelAgent, SessionID: app.sessionID(), Topic: protocol.TopicUsage}).Marshal(protocol.TurnEvent{
		Topic:      protocol.TopicUsage,
		UsageState: &protocol.UsageState{Turn: protocol.Usage{Input: 1200, Output: 340}},
	})
	hub1.Publish(&usage)
	waitFor(t, "active usage", func() bool { return tuistate.Usage.Get().Turn.Input == 1200 })

	_ = server1.Close()
	hub1.Close()
	fake.restart()
	hub2, _ := startServerOn(t, mem, fake)
	fake.useHub(hub2)
	waitFor(t, "reattach", func() bool { return fake.live("session-1") })
	waitFor(t, "indicator cleared", func() bool {
		state := tuistate.Indicator.Get()
		turn := tuistate.Usage.Get().Turn
		return !state.Active && turn.Input == 0 && turn.Output == 0
	})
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

	app := NewTUI(&Options{Dial: testDialer(mem), ResumeID: "session-1"})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	app.subscribe(ctx)
	waitFor(t, "initial attach", func() bool {
		return app.sessionID() == "session-1" && strings.Contains(transcriptText(app), "old answer")
	})

	_ = server1.Close()
	hub1.Close()
	fake.restart()
	hub2, _ := startServerOn(t, mem, fake)
	fake.useHub(hub2)

	waitFor(t, "reattach after restart", func() bool { return fake.live("session-1") })

	want := []threads.Item{
		{Kind: threads.KindUser, Text: "old prompt"},
		{Kind: threads.KindAssistant, Text: "old answer"},
	}
	if got := app.Threads.Snapshot(); !reflect.DeepEqual(got, want) {
		t.Fatalf("transcript = %+v, want %+v", got, want)
	}

	ev := protocol.Envelope{Channel: protocol.ChannelAgent, SessionID: "session-1", Topic: protocol.TopicTextDelta}
	fresh := ev.Marshal(protocol.TurnEvent{Topic: protocol.TopicTextDelta, Text: " fresh"})
	hub2.Publish(&fresh)
	waitFor(t, "fresh delta after restart", func() bool {
		return strings.Contains(transcriptText(app), "old answer fresh")
	})

	app.submit("after restart")
	waitFor(t, "submit accepted", func() bool {
		got := fake.acceptedInput()
		return len(got) == 1 && got[0] == "session-1:after restart"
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

	app := NewTUI(&Options{Dial: testDialer(mem), ResumeID: "session-1"})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	app.subscribe(ctx)
	waitFor(t, "initial attach", func() bool { return app.sessionID() == "session-1" })

	fake.restart()
	app.submit("hi again")
	waitFor(t, "submit retried on the reacquired session", func() bool {
		got := fake.acceptedInput()
		return len(got) == 1 && got[0] == "session-1:hi again"
	})
	if got := transcriptText(app); !strings.Contains(got, "old prompt") {
		t.Fatalf("transcript = %q, want replayed old prompt", got)
	}
}
func TestShouldRestoreUsageAndCWDWhenTranscriptReplays(t *testing.T) {
	previousUI := tuistate.UI.Get()
	previousUsage := tuistate.Usage.Get()
	t.Cleanup(func() {
		tuistate.UI.Set(previousUI)
		tuistate.Usage.Set(previousUsage)
	})
	tuistate.UI.Set(tuistate.UIState{})
	tuistate.Usage.Set(protocol.UsageState{})
	mem, hub, server := startTestServer(t)
	fake := newPoolFake()
	fake.useHub(hub)
	fake.usage = protocol.UsageState{
		Session:       protocol.Usage{Input: 400, Output: 60, TotalTokens: 460},
		ContextUsed:   430,
		ContextWindow: 200000,
		Turns:         7,
		CWD:           "/work/app",
	}
	server.RegisterActions(fake)
	app := NewTUI(&Options{Dial: testDialer(mem)})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	app.subscribe(ctx)
	waitFor(t, "usage restored", func() bool {
		return tuistate.Usage.Get().ContextWindow == 200000 && tuistate.Usage.Get().Turns == 7
	})
	if got := tuistate.UI.Get().CWD; got != "/work/app" {
		t.Fatalf("UI CWD = %q, want /work/app", got)
	}
}

func TestShouldKeepCWDWhenLiveUsageOmitsIt(t *testing.T) {
	previousUI := tuistate.UI.Get()
	previousUsage := tuistate.Usage.Get()
	t.Cleanup(func() {
		tuistate.UI.Set(previousUI)
		tuistate.Usage.Set(previousUsage)
	})
	tuistate.UI.Set(tuistate.UIState{CWD: "/work/app"})
	tuistate.Usage.Set(protocol.UsageState{CWD: "/work/app"})
	app := NewTUI(&Options{})
	envelope := protocol.Envelope{Channel: protocol.ChannelAgent, Topic: protocol.TopicUsage}
	marshaled := envelope.Marshal(protocol.TurnEvent{
		Topic:      protocol.TopicUsage,
		UsageState: &protocol.UsageState{Turn: protocol.Usage{Input: 10, Output: 2}},
	})
	app.handleEnvelope(&marshaled)
	if got := tuistate.Usage.Get().CWD; got != "/work/app" {
		t.Fatalf("usage CWD after live tick = %q, want /work/app kept", got)
	}
}

func TestShouldFollowCWDWhenLiveUsageCarriesAnother(t *testing.T) {
	previousUI := tuistate.UI.Get()
	previousUsage := tuistate.Usage.Get()
	t.Cleanup(func() {
		tuistate.UI.Set(previousUI)
		tuistate.Usage.Set(previousUsage)
	})
	tuistate.UI.Set(tuistate.UIState{CWD: "/work/app"})
	app := NewTUI(&Options{})
	envelope := protocol.Envelope{Channel: protocol.ChannelAgent, Topic: protocol.TopicUsage}
	marshaled := envelope.Marshal(protocol.TurnEvent{
		Topic:      protocol.TopicUsage,
		UsageState: &protocol.UsageState{Turn: protocol.Usage{Input: 1}, CWD: "/work/other"},
	})
	app.handleEnvelope(&marshaled)
	if got := tuistate.UI.Get().CWD; got != "/work/other" {
		t.Fatalf("UI CWD = %q, want /work/other followed", got)
	}
}
