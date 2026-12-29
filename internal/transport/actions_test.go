package transport

import (
	"context"
	"io"
	"log"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/bluespada/ox/internal/logger"
	"github.com/bluespada/ox/internal/network"
	"github.com/bluespada/ox/internal/protocol"
)

type fakeActions struct {
	sessionID           string
	text                string
	model               string
	effort              string
	refModel            string
	refEffort           string
	err                 error
	items               []protocol.TranscriptItem
	turn                *protocol.TurnStatus
	skills              []protocol.Skill
	mentions            []protocol.MentionFile
	mentionQuery        string
	mentionDelay        time.Duration
	reloadAgents        int
	canceled            bool
	spawned             bool
	spawnSystem         string
	closed              bool
	compactInstructions string
	models              []protocol.ModelInfo
	modelQuery          string
	cwd                 string
}

func (f *fakeActions) SubmitInput(_ context.Context, sessionID, text string) (uint64, error) {
	f.sessionID, f.text = sessionID, text
	return 42, f.err
}

func (f *fakeActions) NewAgent(_ context.Context, parentID, sessionID, cwd string, resume, noSession bool) (protocol.AgentRef, error) {
	f.cwd = cwd
	if f.err != nil {
		return protocol.AgentRef{}, f.err
	}
	return protocol.AgentRef{SessionID: sessionID, Seq: 7, Model: f.refModel, Effort: f.refEffort}, nil
}

func (f *fakeActions) Transcript(_ context.Context, sessionID string) (protocol.TranscriptView, error) {
	f.sessionID = sessionID
	if f.err != nil {
		return protocol.TranscriptView{}, f.err
	}
	return protocol.TranscriptView{Items: f.items, Turn: f.turn}, nil
}

func (f *fakeActions) Skills(_ context.Context, sessionID string) ([]protocol.Skill, error) {
	f.sessionID = sessionID
	if f.err != nil {
		return nil, f.err
	}
	return f.skills, nil
}

func (f *fakeActions) Mentions(_ context.Context, sessionID, query string, _ int) ([]protocol.MentionFile, error) {
	f.sessionID = sessionID
	f.mentionQuery = query
	if f.mentionDelay > 0 {
		time.Sleep(f.mentionDelay)
	}
	if f.err != nil {
		return nil, f.err
	}
	return f.mentions, nil
}

func (f *fakeActions) Reload(_ context.Context) (int, error) {
	if f.err != nil {
		return 0, f.err
	}
	return f.reloadAgents, nil
}

func (f *fakeActions) SetModel(_ context.Context, sessionID, model, effort string) (protocol.ModelPayload, error) {
	f.sessionID, f.model, f.effort = sessionID, model, effort
	if f.err != nil {
		return protocol.ModelPayload{}, f.err
	}
	return protocol.ModelPayload{Model: model, Effort: effort}, nil
}

func (f *fakeActions) Models(_ context.Context, sessionID, model string) ([]protocol.ModelInfo, error) {
	f.sessionID, f.modelQuery = sessionID, model
	if f.err != nil {
		return nil, f.err
	}
	return f.models, nil
}

func (f *fakeActions) Cancel(_ context.Context, sessionID string) error {
	f.sessionID = sessionID
	f.canceled = true
	return f.err
}

func (f *fakeActions) Spawn(_ context.Context, parentSessionID string, ephemeral bool, system string) (protocol.AgentRef, error) {
	f.sessionID = parentSessionID
	f.spawned = ephemeral
	f.spawnSystem = system
	return protocol.AgentRef{SessionID: "spawned-child"}, f.err
}

func (f *fakeActions) CloseAgent(_ context.Context, sessionID string) error {
	f.sessionID = sessionID
	f.closed = true
	return f.err
}

func (f *fakeActions) Compact(_ context.Context, sessionID, instructions string) (protocol.CompactionPayload, error) {
	f.sessionID = sessionID
	f.compactInstructions = instructions
	return protocol.CompactionPayload{TokensBefore: 900, TokensAfter: 200, Summary: "summary", DropRows: 3}, f.err
}

func TestShouldSubmitInputThroughActionsRPC(t *testing.T) {
	hub := New()
	defer hub.Close()
	mem := network.NewMemory()
	defer mem.Close()
	listener, err := mem.Listen("ox")
	if err != nil {
		t.Fatal(err)
	}
	server, err := NewServer(listener, hub)
	if err != nil {
		t.Fatal(err)
	}
	actions := &fakeActions{}
	server.RegisterActions(actions)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = server.Serve(ctx) }()
	t.Cleanup(func() { _ = server.Shutdown(nil) }) //nolint:staticcheck // nil waits on the server's bounded shutdown timeout

	conn, err := mem.Dial(ctx, "ox")
	if err != nil {
		t.Fatal(err)
	}
	client := NewClient(conn)
	defer client.Close()
	callCtx, callCancel := context.WithTimeout(ctx, 2*time.Second)
	defer callCancel()
	seq, err := client.SubmitInput(callCtx, "session-1", "hello")
	if err != nil {
		t.Fatalf("SubmitInput() error = %v", err)
	}
	if seq != 42 {
		t.Fatalf("SubmitInput() seq = %d, want 42", seq)
	}
	if actions.sessionID != "session-1" || actions.text != "hello" {
		t.Fatalf("actions got = %+v", actions)
	}
}

func TestShouldSetModelThroughActionsRPC(t *testing.T) {
	hub := New()
	defer hub.Close()
	mem := network.NewMemory()
	defer mem.Close()
	listener, err := mem.Listen("ox")
	if err != nil {
		t.Fatal(err)
	}
	server, err := NewServer(listener, hub)
	if err != nil {
		t.Fatal(err)
	}
	actions := &fakeActions{}
	server.RegisterActions(actions)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = server.Serve(ctx) }()
	t.Cleanup(func() { _ = server.Shutdown(nil) }) //nolint:staticcheck // nil waits on the server's bounded shutdown timeout

	conn, err := mem.Dial(ctx, "ox")
	if err != nil {
		t.Fatal(err)
	}
	client := NewClient(conn)
	defer client.Close()
	callCtx, callCancel := context.WithTimeout(ctx, 2*time.Second)
	defer callCancel()
	selection, err := client.SetModel(callCtx, "session-1", "openai/gpt", "high")
	if err != nil {
		t.Fatalf("SetModel() error = %v", err)
	}
	if selection.Model != "openai/gpt" || selection.Effort != "high" {
		t.Fatalf("SetModel() = %+v, want openai/gpt high", selection)
	}
	if actions.sessionID != "session-1" || actions.model != "openai/gpt" || actions.effort != "high" {
		t.Fatalf("actions got session=%q model=%q effort=%q", actions.sessionID, actions.model, actions.effort)
	}
}

func TestShouldListModelsThroughActionsRPC(t *testing.T) {
	hub := New()
	defer hub.Close()
	mem := network.NewMemory()
	defer mem.Close()
	listener, err := mem.Listen("ox")
	if err != nil {
		t.Fatal(err)
	}
	server, err := NewServer(listener, hub)
	if err != nil {
		t.Fatal(err)
	}
	actions := &fakeActions{models: []protocol.ModelInfo{
		{Ref: "openai/gpt", Name: "GPT", Efforts: []string{"low", "high"}},
	}}
	server.RegisterActions(actions)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = server.Serve(ctx) }()
	t.Cleanup(func() { _ = server.Shutdown(nil) }) //nolint:staticcheck // nil waits on the server's bounded shutdown timeout

	conn, err := mem.Dial(ctx, "ox")
	if err != nil {
		t.Fatal(err)
	}
	client := NewClient(conn)
	defer client.Close()
	callCtx, callCancel := context.WithTimeout(ctx, 2*time.Second)
	defer callCancel()
	got, err := client.Models(callCtx, "session-1", "openai/gpt")
	if err != nil {
		t.Fatalf("Models() error = %v", err)
	}
	if len(got) != 1 || got[0].Ref != "openai/gpt" || got[0].Name != "GPT" || strings.Join(got[0].Efforts, ",") != "low,high" {
		t.Fatalf("Models() = %+v, want openai/gpt with low,high", got)
	}
	if actions.sessionID != "session-1" || actions.modelQuery != "openai/gpt" {
		t.Fatalf("actions got session=%q model=%q", actions.sessionID, actions.modelQuery)
	}
}

func TestShouldCancelTurnThroughActionsRPC(t *testing.T) {
	hub := New()
	defer hub.Close()
	mem := network.NewMemory()
	defer mem.Close()
	listener, err := mem.Listen("ox")
	if err != nil {
		t.Fatal(err)
	}
	server, err := NewServer(listener, hub)
	if err != nil {
		t.Fatal(err)
	}
	actions := &fakeActions{}
	server.RegisterActions(actions)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = server.Serve(ctx) }()
	t.Cleanup(func() { _ = server.Shutdown(nil) }) //nolint:staticcheck // nil waits on the server's bounded shutdown timeout

	conn, err := mem.Dial(ctx, "ox")
	if err != nil {
		t.Fatal(err)
	}
	client := NewClient(conn)
	defer client.Close()
	callCtx, callCancel := context.WithTimeout(ctx, 2*time.Second)
	defer callCancel()
	if err := client.Cancel(callCtx, "session-1"); err != nil {
		t.Fatalf("Cancel() error = %v", err)
	}
	if !actions.canceled || actions.sessionID != "session-1" {
		t.Fatalf("actions got canceled=%t session=%q", actions.canceled, actions.sessionID)
	}
}

func TestShouldCreateAgentThroughActionsRPC(t *testing.T) {
	hub := New()
	defer hub.Close()
	mem := network.NewMemory()
	defer mem.Close()
	listener, err := mem.Listen("ox")
	if err != nil {
		t.Fatal(err)
	}
	server, err := NewServer(listener, hub)
	if err != nil {
		t.Fatal(err)
	}
	actions := &fakeActions{refModel: "openai/gpt", refEffort: "high"}
	server.RegisterActions(actions)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = server.Serve(ctx) }()
	t.Cleanup(func() { _ = server.Shutdown(nil) }) //nolint:staticcheck // nil waits on the server's bounded shutdown timeout
	conn, err := mem.Dial(ctx, "ox")
	if err != nil {
		t.Fatal(err)
	}
	client := NewClient(conn)
	defer client.Close()
	callCtx, callCancel := context.WithTimeout(ctx, 2*time.Second)
	defer callCancel()
	ref, err := client.NewAgent(callCtx, "", "session-1", "/tmp/project", true, false)
	if err != nil {
		t.Fatalf("NewAgent() error = %v", err)
	}
	if ref.SessionID != "session-1" || ref.Seq != 7 || ref.Model != "openai/gpt" || ref.Effort != "high" {
		t.Fatalf("ref = %+v, want session-1 seq 7 openai/gpt high", ref)
	}
	if actions.cwd != "/tmp/project" {
		t.Fatalf("server saw cwd = %q, want /tmp/project", actions.cwd)
	}
}

func TestShouldReturnTranscriptThroughActionsRPC(t *testing.T) {
	hub := New()
	defer hub.Close()
	mem := network.NewMemory()
	defer mem.Close()
	listener, err := mem.Listen("ox")
	if err != nil {
		t.Fatal(err)
	}
	server, err := NewServer(listener, hub)
	if err != nil {
		t.Fatal(err)
	}
	actions := &fakeActions{
		items: []protocol.TranscriptItem{
			{Kind: protocol.TranscriptUser, Text: "hi"},
			{Kind: protocol.TranscriptReasoning, Text: "think", ThinkingMs: 1200},
			{Kind: protocol.TranscriptTool, Name: "read", Text: "ok", ToolMs: 700},
			{Kind: protocol.TranscriptAssistant, Text: "done", TurnMs: 3400},
		},
		turn: &protocol.TurnStatus{Status: "reasoning", Input: 1200, Output: 340, StartedMs: 1700000000000},
	}
	server.RegisterActions(actions)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = server.Serve(ctx) }()
	t.Cleanup(func() { _ = server.Shutdown(nil) }) //nolint:staticcheck // nil waits on the server's bounded shutdown timeout
	conn, err := mem.Dial(ctx, "ox")
	if err != nil {
		t.Fatal(err)
	}
	client := NewClient(conn)
	defer client.Close()
	callCtx, callCancel := context.WithTimeout(ctx, 2*time.Second)
	defer callCancel()
	view, err := client.Transcript(callCtx, "session-1")
	if err != nil {
		t.Fatalf("Transcript() error = %v", err)
	}
	if actions.sessionID != "session-1" {
		t.Fatalf("transcript session = %q, want session-1", actions.sessionID)
	}
	want := protocol.TranscriptView{
		Items: []protocol.TranscriptItem{
			{Kind: protocol.TranscriptUser, Text: "hi"},
			{Kind: protocol.TranscriptReasoning, Text: "think", ThinkingMs: 1200},
			{Kind: protocol.TranscriptTool, Name: "read", Text: "ok", ToolMs: 700},
			{Kind: protocol.TranscriptAssistant, Text: "done", TurnMs: 3400},
		},
		Turn: &protocol.TurnStatus{Status: "reasoning", Input: 1200, Output: 340, StartedMs: 1700000000000},
	}
	if !reflect.DeepEqual(view, want) {
		t.Fatalf("Transcript() = %+v, want %+v", view, want)
	}
}

func TestShouldReloadThroughActionsRPC(t *testing.T) {
	hub := New()
	defer hub.Close()
	mem := network.NewMemory()
	defer mem.Close()
	listener, err := mem.Listen("ox")
	if err != nil {
		t.Fatal(err)
	}
	server, err := NewServer(listener, hub)
	if err != nil {
		t.Fatal(err)
	}
	server.RegisterActions(&fakeActions{reloadAgents: 3})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = server.Serve(ctx) }()
	t.Cleanup(func() { _ = server.Shutdown(nil) }) //nolint:staticcheck // nil waits on the server's bounded shutdown timeout
	conn, err := mem.Dial(ctx, "ox")
	if err != nil {
		t.Fatal(err)
	}
	client := NewClient(conn)
	defer client.Close()
	callCtx, callCancel := context.WithTimeout(ctx, 2*time.Second)
	defer callCancel()
	agents, err := client.Reload(callCtx)
	if err != nil {
		t.Fatalf("Reload() error = %v", err)
	}
	if agents != 3 {
		t.Fatalf("Reload() agents = %d, want 3", agents)
	}
}

func TestShouldListSkillsThroughActionsRPC(t *testing.T) {
	hub := New()
	defer hub.Close()
	mem := network.NewMemory()
	defer mem.Close()
	listener, err := mem.Listen("ox")
	if err != nil {
		t.Fatal(err)
	}
	server, err := NewServer(listener, hub)
	if err != nil {
		t.Fatal(err)
	}
	actions := &fakeActions{skills: []protocol.Skill{
		{Name: "teach-me", Description: "explain a concept"},
	}}
	server.RegisterActions(actions)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = server.Serve(ctx) }()
	t.Cleanup(func() { _ = server.Shutdown(nil) }) //nolint:staticcheck // nil waits on the server's bounded shutdown timeout
	conn, err := mem.Dial(ctx, "ox")
	if err != nil {
		t.Fatal(err)
	}
	client := NewClient(conn)
	defer client.Close()
	callCtx, callCancel := context.WithTimeout(ctx, 2*time.Second)
	defer callCancel()
	skills, err := client.Skills(callCtx, "session-1")
	if err != nil {
		t.Fatalf("Skills() error = %v", err)
	}
	if actions.sessionID != "session-1" {
		t.Fatalf("skills session = %q, want session-1", actions.sessionID)
	}
	if len(skills) != 1 || skills[0].Name != "teach-me" || skills[0].Description != "explain a concept" {
		t.Fatalf("skills = %+v, want teach-me", skills)
	}
}

func TestShouldSearchMentionsThroughActionsRPC(t *testing.T) {
	hub := New()
	defer hub.Close()
	mem := network.NewMemory()
	defer mem.Close()
	listener, err := mem.Listen("ox")
	if err != nil {
		t.Fatal(err)
	}
	server, err := NewServer(listener, hub)
	if err != nil {
		t.Fatal(err)
	}
	actions := &fakeActions{mentions: []protocol.MentionFile{{Path: "cmd/ox/main.go"}}}
	server.RegisterActions(actions)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = server.Serve(ctx) }()
	t.Cleanup(func() { _ = server.Shutdown(nil) }) //nolint:staticcheck // nil waits on the server's bounded shutdown timeout
	conn, err := mem.Dial(ctx, "ox")
	if err != nil {
		t.Fatal(err)
	}
	client := NewClient(conn)
	defer client.Close()
	callCtx, callCancel := context.WithTimeout(ctx, 2*time.Second)
	defer callCancel()
	files, err := client.Mentions(callCtx, "session-1", "om", 5)
	if err != nil {
		t.Fatalf("Mentions() error = %v", err)
	}
	if actions.sessionID != "session-1" || actions.mentionQuery != "om" {
		t.Fatalf("mentions got session %q query %q, want session-1 and om", actions.sessionID, actions.mentionQuery)
	}
	if len(files) != 1 || files[0].Path != "cmd/ox/main.go" {
		t.Fatalf("mentions = %+v, want cmd/ox/main.go", files)
	}
}

func TestShouldRouteLateTTRPCResponsesThroughTheOxLogger(t *testing.T) {
	hub := New()
	defer hub.Close()
	mem := network.NewMemory()
	defer mem.Close()
	listener, err := mem.Listen("ox")
	if err != nil {
		t.Fatal(err)
	}
	server, err := NewServer(listener, hub)
	if err != nil {
		t.Fatal(err)
	}
	server.RegisterActions(&fakeActions{mentionDelay: 120 * time.Millisecond})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = server.Serve(ctx) }()
	t.Cleanup(func() { _ = server.Shutdown(nil) }) //nolint:staticcheck // nil waits on the server's bounded shutdown timeout
	conn, err := mem.Dial(ctx, "ox")
	if err != nil {
		t.Fatal(err)
	}
	client := NewClient(conn)
	defer client.Close()

	previous := logger.GetLevel()
	logger.SetLevel(logger.LevelWarn)
	t.Cleanup(func() { logger.SetLevel(previous) })
	log.SetOutput(io.Discard)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	records := make(chan string, 8)
	stop := logger.Observe(func(_, scope, message string) {
		if scope == "ttrpc" {
			records <- message
		}
	})
	defer stop()

	callCtx, callCancel := context.WithTimeout(ctx, 20*time.Millisecond)
	defer callCancel()
	if _, err := client.Mentions(callCtx, "session-1", "q", 5); err == nil {
		t.Fatal("Mentions() error = nil, want deadline exceeded")
	}
	select {
	case got := <-records:
		if !strings.Contains(got, "inactive stream") {
			t.Fatalf("ttrpc log = %q, want inactive stream", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no ttrpc log observed after the late response")
	}
}

func TestShouldCarryNoticeLevelThroughTheTranscriptRPC(t *testing.T) {
	hub := New()
	defer hub.Close()
	mem := network.NewMemory()
	defer mem.Close()
	listener, err := mem.Listen("ox")
	if err != nil {
		t.Fatal(err)
	}
	server, err := NewServer(listener, hub)
	if err != nil {
		t.Fatal(err)
	}
	actions := &fakeActions{items: []protocol.TranscriptItem{
		{Kind: protocol.TranscriptNotice, Level: protocol.NoticeWarn, Text: "aborted"},
	}}
	server.RegisterActions(actions)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = server.Serve(ctx) }()
	t.Cleanup(func() { _ = server.Shutdown(nil) }) //nolint:staticcheck // nil waits on the server's bounded shutdown timeout
	conn, err := mem.Dial(ctx, "ox")
	if err != nil {
		t.Fatal(err)
	}
	client := NewClient(conn)
	defer client.Close()
	callCtx, callCancel := context.WithTimeout(ctx, 2*time.Second)
	defer callCancel()

	view, err := client.Transcript(callCtx, "session-1")
	if err != nil {
		t.Fatalf("Transcript() error = %v", err)
	}
	want := protocol.TranscriptView{Items: []protocol.TranscriptItem{
		{Kind: protocol.TranscriptNotice, Level: protocol.NoticeWarn, Text: "aborted"},
	}}
	if !reflect.DeepEqual(view, want) {
		t.Fatalf("Transcript() = %+v, want %+v", view, want)
	}
}

func TestShouldCarryCompactionTokensThroughTheTranscriptRPC(t *testing.T) {
	hub := New()
	defer hub.Close()
	mem := network.NewMemory()
	defer mem.Close()
	listener, err := mem.Listen("ox")
	if err != nil {
		t.Fatal(err)
	}
	server, err := NewServer(listener, hub)
	if err != nil {
		t.Fatal(err)
	}
	actions := &fakeActions{items: []protocol.TranscriptItem{
		{Kind: protocol.TranscriptCompaction, Text: "summary", TokensBefore: 12000, TokensAfter: 3200},
	}}
	server.RegisterActions(actions)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = server.Serve(ctx) }()
	t.Cleanup(func() { _ = server.Shutdown(nil) }) //nolint:staticcheck // nil waits on the server's bounded shutdown timeout
	conn, err := mem.Dial(ctx, "ox")
	if err != nil {
		t.Fatal(err)
	}
	client := NewClient(conn)
	defer client.Close()
	callCtx, callCancel := context.WithTimeout(ctx, 2*time.Second)
	defer callCancel()

	view, err := client.Transcript(callCtx, "session-1")
	if err != nil {
		t.Fatalf("Transcript() error = %v", err)
	}
	want := protocol.TranscriptView{Items: []protocol.TranscriptItem{
		{Kind: protocol.TranscriptCompaction, Text: "summary", TokensBefore: 12000, TokensAfter: 3200},
	}}
	if !reflect.DeepEqual(view, want) {
		t.Fatalf("Transcript() = %+v, want %+v", view, want)
	}
}
