package agent

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/bluespada/ox/internal/core/sessions"
	"github.com/bluespada/ox/internal/protocol"
)

func TestShouldProjectCommittedNoticeEntriesAsTranscriptNoticeRows(t *testing.T) {
	root := t.TempDir()
	cwd := t.TempDir()
	store, err := sessions.CreateStore(root, cwd, sessions.StoreOptions{})
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	user := protocol.Message{Role: protocol.RoleUser, Text: "hi"}
	if _, err := store.StageMessage(&user, &sessions.MessageMeta{}); err != nil {
		t.Fatalf("StageMessage() error = %v", err)
	}
	if _, err := store.StageNotice(sessions.NoticeWarn, "aborted"); err != nil {
		t.Fatalf("StageNotice() error = %v", err)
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
			{Kind: protocol.TranscriptUser, Text: "hi"},
			{Kind: protocol.TranscriptNotice, Level: protocol.NoticeWarn, Text: "aborted"},
		},
		Usage: protocol.UsageState{Turns: 1, CWD: cwd},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Transcript() = %+v, want %+v", got, want)
	}
}

func TestShouldCommitAnAbortNoticeWhenTurnIsCanceled(t *testing.T) {
	store, err := sessions.CreateStore(t.TempDir(), "/work/proj", sessions.StoreOptions{})
	if err != nil {
		t.Fatalf("CreateStore error: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	var built *Agent
	turn := Turn{
		Request: turnRequest(),
		Stream: func(ctx context.Context, _ *protocol.Request) (protocol.Stream, error) {
			built.Cancel()
			return cancelStream{ctx: ctx}, nil
		},
		Hooks:    Hooks{OnAgent: func(a *Agent) { built = a }},
		Store:    store,
		UserText: "hi",
	}

	if _, err := RunTurn(context.Background(), &turn, nil); !errors.Is(err, ErrCanceled) {
		t.Fatalf("RunTurn() error = %v, want ErrCanceled", err)
	}
	entries := store.Entries()
	if len(entries) != 2 {
		t.Fatalf("entries = %d (%+v), want the user message and the abort notice", len(entries), entries)
	}
	if entries[1].Type != sessions.KindNotice || entries[1].Level != sessions.NoticeWarn || entries[1].Text != "aborted" {
		t.Fatalf("entry 1 = %+v, want notice warn aborted", entries[1])
	}
}

func TestShouldDiscardTheAbortNoticeWhenCanceledCommitFails(t *testing.T) {
	store, err := sessions.CreateStore(t.TempDir(), "/work/proj", sessions.StoreOptions{})
	if err != nil {
		t.Fatalf("CreateStore error: %v", err)
	}
	var built *Agent
	turn := Turn{
		Request: turnRequest(),
		Stream: func(ctx context.Context, _ *protocol.Request) (protocol.Stream, error) {
			built.Cancel()
			_ = store.Close()
			return cancelStream{ctx: ctx}, nil
		},
		Hooks:    Hooks{OnAgent: func(a *Agent) { built = a }},
		Store:    store,
		UserText: "hi",
	}

	if _, err := RunTurn(context.Background(), &turn, nil); !errors.Is(err, ErrCanceled) {
		t.Fatalf("RunTurn() error = %v, want ErrCanceled", err)
	}
	if entries := store.LiveEntries(); len(entries) != 0 {
		t.Fatalf("LiveEntries() = %+v, want nothing left after a failed commit", entries)
	}
}
