package agent

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/bluespada/ox/internal/core/sessions"
	"github.com/bluespada/ox/internal/protocol"
)

func waitTurnEvent(t *testing.T, events <-chan protocol.TurnEvent, topic protocol.Topic) {
	t.Helper()
	deadline := time.After(3 * time.Second)
	for {
		select {
		case ev := <-events:
			if ev.Topic == topic {
				return
			}
		case <-deadline:
			t.Fatalf("timed out waiting for %s", topic)
		}
	}
}

func TestShouldKeepPromptAndErrorNoticeWhenTurnFails(t *testing.T) {
	store, err := sessions.CreateStore(t.TempDir(), "/work/proj", sessions.StoreOptions{})
	if err != nil {
		t.Fatalf("CreateStore error: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	script := &streamScript{err: errors.New("boom")}
	turn := Turn{Request: turnRequest(), Stream: script.stream, Store: store, UserText: "hi"}
	if _, err := RunTurn(context.Background(), &turn, nil); err == nil {
		t.Fatal("RunTurn() error = nil, want boom")
	}
	entries := store.Entries()
	if len(entries) != 2 {
		t.Fatalf("entries = %d, want the prompt and the error notice", len(entries))
	}
	if entries[0].Message == nil || entries[0].Message.Text != "hi" {
		t.Fatalf("entry 0 = %+v, want the durable prompt", entries[0])
	}
	if entries[1].Type != sessions.KindNotice || entries[1].Level != sessions.NoticeError || entries[1].Text != "boom" {
		t.Fatalf("entry 1 = %+v, want notice error boom", entries[1])
	}
}

func TestShouldResumeSessionHistoryThroughStore(t *testing.T) {
	root := t.TempDir()
	cwd := t.TempDir()
	events := make(chan protocol.TurnEvent, 16)
	manager := NewSessionManager(SessionConfig{Root: root, CWD: cwd})
	svc := NewService(context.Background(), ServiceOptions{
		ID:       "agent-1",
		Sessions: manager,
		Emit:     func(ev protocol.TurnEvent) { events <- ev },
		Setup: func() (TurnSetup, error) {
			script := &streamScript{events: [][]protocol.Event{{
				doneMessage(&protocol.AssistantMessage{Text: "first answer", StopReason: protocol.StopReasonStop}),
			}}}
			return TurnSetup{Stream: script.stream}, nil
		},
	})
	if _, err := svc.Submit("hello"); err != nil {
		t.Fatalf("Submit() error = %v", err)
	}
	waitTurnEvent(t, events, protocol.TopicTurnEnd)
	sessionID := manager.Active().ID()
	svc.Close()

	resumed := NewSessionManager(SessionConfig{Root: root, CWD: cwd})
	if err := resumed.Resume(sessionID); err != nil {
		t.Fatalf("Resume() error = %v", err)
	}
	var script2 *streamScript
	svc2 := NewService(context.Background(), ServiceOptions{
		ID:       "agent-1",
		Sessions: resumed,
		Emit:     func(ev protocol.TurnEvent) { events <- ev },
		Setup: func() (TurnSetup, error) {
			script2 = &streamScript{events: [][]protocol.Event{{
				doneMessage(&protocol.AssistantMessage{Text: "second answer", StopReason: protocol.StopReasonStop}),
			}}}
			return TurnSetup{Stream: script2.stream}, nil
		},
	})
	defer svc2.Close()
	if _, err := svc2.Submit("again"); err != nil {
		t.Fatalf("Submit() second error = %v", err)
	}
	waitTurnEvent(t, events, protocol.TopicTurnEnd)
	if len(script2.requests) != 1 {
		t.Fatalf("requests = %d, want 1", len(script2.requests))
	}
	got := script2.requests[0].Messages
	if len(got) != 3 {
		t.Fatalf("resumed request messages = %d (%+v), want user, assistant, user", len(got), got)
	}
	if got[0].Text != "hello" || got[1].Text != "first answer" || got[2].Text != "again" {
		t.Fatalf("resumed messages = %+v, want prior history plus new user input", got)
	}
}
