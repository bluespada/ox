package agent

import (
	"context"
	"reflect"
	"testing"

	"github.com/bluespada/ox/internal/core/sessions"
	"github.com/bluespada/ox/internal/protocol"
)

func TestShouldReplayPersistedPartialAsAssistantRowWhenSessionReopens(t *testing.T) {
	root := t.TempDir()
	cwd := t.TempDir()
	store, err := sessions.CreateStore(root, cwd, sessions.StoreOptions{})
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	hi := protocol.Message{Role: protocol.RoleUser, Text: "hi"}
	if _, err := store.AppendMessage(&hi, &sessions.MessageMeta{}); err != nil {
		t.Fatalf("AppendMessage() error = %v", err)
	}
	if err := store.SetPartial("half an answer"); err != nil {
		t.Fatalf("SetPartial() error = %v", err)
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

	want := []protocol.TranscriptItem{
		{Kind: protocol.TranscriptUser, Text: "hi"},
		{Kind: protocol.TranscriptAssistant, Text: "half an answer"},
	}
	if !reflect.DeepEqual(got.Items, want) {
		t.Fatalf("Transcript().Items = %+v, want %+v", got.Items, want)
	}
}

func TestShouldOmitPartialRowWhenNoPartialRecorded(t *testing.T) {
	root := t.TempDir()
	cwd := t.TempDir()
	store, err := sessions.CreateStore(root, cwd, sessions.StoreOptions{})
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	hi := protocol.Message{Role: protocol.RoleUser, Text: "hi"}
	if _, err := store.AppendMessage(&hi, &sessions.MessageMeta{}); err != nil {
		t.Fatal(err)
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

	want := []protocol.TranscriptItem{{Kind: protocol.TranscriptUser, Text: "hi"}}
	if !reflect.DeepEqual(got.Items, want) {
		t.Fatalf("Transcript().Items = %+v, want %+v", got.Items, want)
	}
}
