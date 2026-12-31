package agent

import (
	"context"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/bluespada/ox/internal/core/sessions"
	"github.com/bluespada/ox/internal/protocol"
)

// Close drains the running turn instead of cancelling it, so a turn in flight
// at shutdown commits both its prompt and its answer.

func releaseOnce(closer func()) func() {
	var once sync.Once
	return func() { once.Do(closer) }
}

func TestShouldFinishAndCommitTheRunningTurnWhenServiceCloses(t *testing.T) {
	root := t.TempDir()
	cwd := t.TempDir()
	entered := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	releaseTurn := func() { once.Do(func() { close(release) }) }
	t.Cleanup(releaseTurn)
	manager := NewSessionManager(SessionConfig{Root: root, CWD: cwd})
	svc := NewService(context.Background(), ServiceOptions{
		ID:       "agent-1",
		Sessions: manager,
		Setup: func() (TurnSetup, error) {
			return TurnSetup{Stream: func(ctx context.Context, _ *protocol.Request) (protocol.Stream, error) {
				close(entered)
				<-release
				return &fakeStream{events: []protocol.Event{
					doneMessage(&protocol.AssistantMessage{Text: "final answer", StopReason: protocol.StopReasonStop}),
				}}, nil
			}}, nil
		},
	})
	if _, err := svc.Submit("question"); err != nil {
		t.Fatalf("Submit() error = %v", err)
	}
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("turn never reached the provider")
	}
	sessionID := manager.Active().ID()
	closed := make(chan struct{})
	go func() {
		svc.Close()
		close(closed)
	}()
	releaseTurn()
	select {
	case <-closed:
	case <-time.After(2 * time.Second):
		t.Fatal("Service.Close() did not return after the turn finished")
	}

	reopened, err := sessions.OpenStore(root, sessionID, sessions.StoreOptions{})
	if err != nil {
		t.Fatalf("OpenStore() error = %v", err)
	}
	defer func() { _ = reopened.Close() }()
	want := []protocol.Message{
		{Role: protocol.RoleUser, Text: "question"},
		{Role: protocol.RoleAssistant, Text: "final answer"},
	}
	if got := reopened.Transcript(); !reflect.DeepEqual(got, want) {
		t.Fatalf("reopened Transcript() = %+v, want %+v", got, want)
	}
}

func TestShouldDropQueuedPromptThatNeverStartedWhenClosed(t *testing.T) {
	root := t.TempDir()
	cwd := t.TempDir()
	entered := make(chan struct{})
	release := make(chan struct{})
	var enteredOnce, releaseOnce sync.Once
	releaseTurn := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(releaseTurn)
	manager := NewSessionManager(SessionConfig{Root: root, CWD: cwd})
	svc := NewService(context.Background(), ServiceOptions{
		ID:       "agent-1",
		Sessions: manager,
		Setup: func() (TurnSetup, error) {
			return TurnSetup{Stream: func(ctx context.Context, _ *protocol.Request) (protocol.Stream, error) {
				enteredOnce.Do(func() { close(entered) })
				<-release
				return &fakeStream{events: []protocol.Event{
					doneMessage(&protocol.AssistantMessage{Text: "first", StopReason: protocol.StopReasonStop}),
				}}, nil
			}}, nil
		},
	})
	if _, err := svc.Submit("first question"); err != nil {
		t.Fatalf("Submit(first) error = %v", err)
	}
	<-entered
	if _, err := svc.Submit("queued question"); err != nil {
		t.Fatalf("Submit(queued) error = %v", err)
	}
	sessionID := manager.Active().ID()
	closed := make(chan struct{})
	go func() {
		svc.Close()
		close(closed)
	}()
	deadline := time.Now().Add(time.Second)
	for !svc.draining.Load() && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	releaseTurn()
	<-closed

	reopened, err := sessions.OpenStore(root, sessionID, sessions.StoreOptions{})
	if err != nil {
		t.Fatalf("OpenStore() error = %v", err)
	}
	defer func() { _ = reopened.Close() }()
	if got := len(reopened.Transcript()); got != 2 {
		t.Fatalf("transcript rows = %d, want only the started turn committed", got)
	}
}
