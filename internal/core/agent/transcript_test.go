package agent

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/bluespada/ox/internal/core/sessions"
	"github.com/bluespada/ox/internal/protocol"
)

func TestShouldReplayCommittedTurnsAsTranscriptRows(t *testing.T) {
	root := t.TempDir()
	cwd := t.TempDir()
	store, err := sessions.CreateStore(root, cwd, sessions.StoreOptions{})
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	sessionID := store.ID()
	messages := []protocol.Message{
		{Role: protocol.RoleUser, Text: "list files"},
		{Role: protocol.RoleAssistant, ToolCalls: []protocol.ToolCall{{ID: "c1", Name: "read", Arguments: json.RawMessage(`{"path":"a.go"}`)}}},
		{Role: protocol.RoleTool, ToolCallID: "c1", ToolName: "read", Text: "package a"},
		{Role: protocol.RoleAssistant, Reasoning: "checking", Text: "done"},
	}
	for i := range messages {
		if _, err := store.StageMessage(&messages[i], &sessions.MessageMeta{}); err != nil {
			t.Fatalf("StageMessage() error = %v", err)
		}
	}
	if err := store.CommitTurn(); err != nil {
		t.Fatalf("CommitTurn() error = %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	manager := NewSessionManager(SessionConfig{Root: root, CWD: cwd})
	if err := manager.Resume(sessionID); err != nil {
		t.Fatalf("Resume() error = %v", err)
	}
	svc := NewService(context.Background(), ServiceOptions{ID: "agent-1", Sessions: manager})
	defer svc.Close()

	pending := []protocol.Message{
		{Role: protocol.RoleUser, Text: "in flight"},
		{Role: protocol.RoleAssistant, ToolCalls: []protocol.ToolCall{{
			ID:        "c2",
			Name:      "codemode",
			Arguments: json.RawMessage(`{"code":"1","status":"inspect"}`),
		}}},
	}
	for i := range pending {
		if _, err := manager.Active().StageMessage(&pending[i], &sessions.MessageMeta{}); err != nil {
			t.Fatalf("StageMessage(pending) error = %v", err)
		}
	}
	got := svc.Transcript()
	want := protocol.TranscriptView{
		Items: []protocol.TranscriptItem{
			{Kind: protocol.TranscriptUser, Text: "list files"},
			{Kind: protocol.TranscriptTool, Name: "read", Args: `{"path":"a.go"}`, Text: "package a"},
			{Kind: protocol.TranscriptReasoning, Text: "checking"},
			{Kind: protocol.TranscriptAssistant, Text: "done"},
			{Kind: protocol.TranscriptUser, Text: "in flight"},
			{Kind: protocol.TranscriptTool, Name: "codemode", Args: `{"code":"1","status":"inspect"}`},
		},
		Usage: protocol.UsageState{Turns: 2, CWD: cwd},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Transcript() = %+v, want %+v", got, want)
	}
}

func TestShouldCarryStoredDurationsOnTranscriptRows(t *testing.T) {
	root := t.TempDir()
	cwd := t.TempDir()
	store, err := sessions.CreateStore(root, cwd, sessions.StoreOptions{})
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	call := protocol.ToolCall{ID: "c1", Name: "read", Arguments: json.RawMessage(`{"path":"a.go"}`)}
	user := protocol.Message{Role: protocol.RoleUser, Text: "q"}
	assistant := protocol.Message{Role: protocol.RoleAssistant, ToolCalls: []protocol.ToolCall{call}}
	tool := protocol.Message{Role: protocol.RoleTool, ToolCallID: "c1", ToolName: "read", Text: "ok"}
	final := protocol.Message{Role: protocol.RoleAssistant, Reasoning: "think", Text: "done"}
	if _, err := store.StageMessage(&user, &sessions.MessageMeta{}); err != nil {
		t.Fatalf("StageMessage(user) error = %v", err)
	}
	if _, err := store.StageMessage(&assistant, &sessions.MessageMeta{}); err != nil {
		t.Fatalf("StageMessage(assistant) error = %v", err)
	}
	if _, err := store.StageMessage(&tool, &sessions.MessageMeta{ToolMs: 700}); err != nil {
		t.Fatalf("StageMessage(tool) error = %v", err)
	}
	if _, err := store.StageMessage(&final, &sessions.MessageMeta{ThinkingMs: 3000, TurnMs: 4000}); err != nil {
		t.Fatalf("StageMessage(final) error = %v", err)
	}
	if err := store.CommitTurn(); err != nil {
		t.Fatalf("CommitTurn() error = %v", err)
	}
	sessionID := store.ID()
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	manager := NewSessionManager(SessionConfig{Root: root, CWD: cwd})
	if err := manager.Resume(sessionID); err != nil {
		t.Fatalf("Resume() error = %v", err)
	}
	svc := NewService(context.Background(), ServiceOptions{ID: "agent-1", Sessions: manager})
	defer svc.Close()

	got := svc.Transcript()

	want := protocol.TranscriptView{
		Items: []protocol.TranscriptItem{
			{Kind: protocol.TranscriptUser, Text: "q"},
			{Kind: protocol.TranscriptTool, Name: "read", Args: `{"path":"a.go"}`, Text: "ok", ToolMs: 700},
			{Kind: protocol.TranscriptReasoning, Text: "think", ThinkingMs: 3000},
			{Kind: protocol.TranscriptAssistant, Text: "done", TurnMs: 4000},
		},
		Usage: protocol.UsageState{Turns: 1, CWD: cwd},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Transcript() = %+v, want %+v", got, want)
	}
}
