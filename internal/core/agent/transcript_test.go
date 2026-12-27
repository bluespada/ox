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
		if _, err := store.StageMessage(&messages[i], sessions.MessageMeta{}); err != nil {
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
		if _, err := manager.Active().StageMessage(&pending[i], sessions.MessageMeta{}); err != nil {
			t.Fatalf("StageMessage(pending) error = %v", err)
		}
	}
	got := svc.Transcript()
	want := []protocol.TranscriptItem{
		{Kind: protocol.TranscriptUser, Text: "list files"},
		{Kind: protocol.TranscriptTool, Name: "read", Args: `{"path":"a.go"}`, Text: "package a"},
		{Kind: protocol.TranscriptReasoning, Text: "checking"},
		{Kind: protocol.TranscriptAssistant, Text: "done"},
		{Kind: protocol.TranscriptUser, Text: "in flight"},
		{Kind: protocol.TranscriptTool, Name: "codemode", Args: `{"code":"1","status":"inspect"}`},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Transcript() = %+v, want %+v", got, want)
	}
}
