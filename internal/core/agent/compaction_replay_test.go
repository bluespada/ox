package agent

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/bluespada/ox/internal/core/sessions"
	"github.com/bluespada/ox/internal/protocol"
)

func TestShouldReplayACompactionEntryAsACompactionRow(t *testing.T) {
	root := t.TempDir()
	cwd := t.TempDir()
	store, err := sessions.CreateStore(root, cwd, sessions.StoreOptions{})
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	long := strings.Repeat("a", 4000)
	messages := []protocol.Message{
		{Role: protocol.RoleUser, Text: long},
		{Role: protocol.RoleAssistant, Text: long},
		{Role: protocol.RoleUser, Text: "tail"},
		{Role: protocol.RoleAssistant, Text: "tail answer"},
	}
	for i := range messages {
		if _, err := store.AppendMessage(&messages[i], &sessions.MessageMeta{}); err != nil {
			t.Fatalf("AppendMessage() error = %v", err)
		}
	}
	result, err := store.CompactWith(context.Background(), 4, "", fixedSummary{"## Goal\nkeep"})
	if err != nil {
		t.Fatalf("CompactWith() error = %v", err)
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
			{Kind: protocol.TranscriptCompaction, Text: "## Goal\nkeep", TokensBefore: int64(result.TokensBefore), TokensAfter: int64(result.TokensAfter)},
			{Kind: protocol.TranscriptUser, Text: "tail"},
			{Kind: protocol.TranscriptAssistant, Text: "tail answer"},
		},
		Usage: protocol.UsageState{Turns: 2, CWD: cwd},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Transcript() = %+v, want %+v", got, want)
	}
}

type fixedSummary struct{ text string }

func (s fixedSummary) Summarize(context.Context, string, string) (string, *protocol.Usage, error) {
	return s.text, nil, nil
}
