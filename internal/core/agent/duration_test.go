package agent

import (
	"context"
	"encoding/json"
	"io"
	"testing"
	"time"

	"github.com/bluespada/ox/internal/core/sessions"
	"github.com/bluespada/ox/internal/protocol"
)

type testClock struct {
	at time.Time
}

func (c *testClock) Now() time.Time { return c.at }

func (c *testClock) advance(d time.Duration) { c.at = c.at.Add(d) }

type clockedEvent struct {
	advance time.Duration
	event   protocol.Event
}

type clockedScript struct {
	clock   *testClock
	streams [][]clockedEvent
	next    int
}

func (s *clockedScript) stream(_ context.Context, _ *protocol.Request) (protocol.Stream, error) {
	steps := s.streams[s.next]
	s.next++
	return &clockedStream{clock: s.clock, steps: steps}, nil
}

type clockedStream struct {
	clock *testClock
	steps []clockedEvent
	next  int
}

func (s *clockedStream) Next() (protocol.Event, error) {
	if s.next >= len(s.steps) {
		return protocol.Event{}, io.EOF
	}
	step := s.steps[s.next]
	s.next++
	s.clock.advance(step.advance)
	return step.event, nil
}

func (s *clockedStream) Close() error { return nil }

type clockedTool struct {
	clock *testClock
	delay time.Duration
	name  string
}

func (t *clockedTool) Definition() protocol.ToolDefinition {
	return protocol.ToolDefinition{Name: t.name}
}

func (t *clockedTool) Call(context.Context, json.RawMessage) (string, error) {
	t.clock.advance(t.delay)
	return "ok", nil
}

func durationTestClock() *testClock {
	return &testClock{at: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)}
}

func TestShouldStoreThinkingDurationWhenReasoningStreams(t *testing.T) {
	clock := durationTestClock()
	script := &clockedScript{clock: clock, streams: [][]clockedEvent{{
		{advance: time.Second, event: protocol.Event{Type: protocol.EventReasoningDelta, Delta: "think"}},
		{advance: 3 * time.Second, event: protocol.Event{Type: protocol.EventTextDelta, Delta: "hi"}},
		{event: doneMessage(&protocol.AssistantMessage{Text: "hi", StopReason: protocol.StopReasonStop})},
	}}}
	store, err := sessions.CreateStore(t.TempDir(), "/work/proj", sessions.StoreOptions{})
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	turn := Turn{Request: turnRequest(), Stream: script.stream, Store: store, UserText: "q", Now: clock.Now}

	if _, err := RunTurn(context.Background(), &turn, nil); err != nil {
		t.Fatalf("RunTurn() error = %v", err)
	}

	entries := store.Entries()
	if len(entries) != 2 {
		t.Fatalf("entries = %d, want 2", len(entries))
	}
	if entries[1].ThinkingMs != 3000 {
		t.Fatalf("thinking duration = %d, want 3000", entries[1].ThinkingMs)
	}
}

func TestShouldLeaveThinkingDurationZeroWhenStreamHasNoReasoning(t *testing.T) {
	clock := durationTestClock()
	script := &clockedScript{clock: clock, streams: [][]clockedEvent{{
		{event: doneMessage(&protocol.AssistantMessage{Text: "hi", StopReason: protocol.StopReasonStop})},
	}}}
	store, err := sessions.CreateStore(t.TempDir(), "/work/proj", sessions.StoreOptions{})
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	turn := Turn{Request: turnRequest(), Stream: script.stream, Store: store, UserText: "q", Now: clock.Now}

	if _, err := RunTurn(context.Background(), &turn, nil); err != nil {
		t.Fatalf("RunTurn() error = %v", err)
	}

	entries := store.Entries()
	if len(entries) != 2 {
		t.Fatalf("entries = %d, want 2", len(entries))
	}
	if entries[1].ThinkingMs != 0 {
		t.Fatalf("thinking duration = %d, want 0", entries[1].ThinkingMs)
	}
}

func TestShouldStoreTurnDurationWhenTurnCommits(t *testing.T) {
	clock := durationTestClock()
	script := &clockedScript{clock: clock, streams: [][]clockedEvent{{
		{advance: 5 * time.Second, event: doneMessage(&protocol.AssistantMessage{Text: "hi", StopReason: protocol.StopReasonStop})},
	}}}
	store, err := sessions.CreateStore(t.TempDir(), "/work/proj", sessions.StoreOptions{})
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	turn := Turn{Request: turnRequest(), Stream: script.stream, Store: store, UserText: "q", Now: clock.Now}

	if _, err := RunTurn(context.Background(), &turn, nil); err != nil {
		t.Fatalf("RunTurn() error = %v", err)
	}

	entries := store.Entries()
	if len(entries) != 2 {
		t.Fatalf("entries = %d, want 2", len(entries))
	}
	if entries[0].TurnMs != 0 {
		t.Errorf("user TurnMs = %d, want 0", entries[0].TurnMs)
	}
	if entries[1].TurnMs != 5000 {
		t.Fatalf("assistant TurnMs = %d, want 5000", entries[1].TurnMs)
	}
}

func TestShouldStoreToolDurationWhenToolRuns(t *testing.T) {
	clock := durationTestClock()
	call := protocol.ToolCall{ID: "c1", Name: "calc", Arguments: json.RawMessage("{}")}
	script := &clockedScript{clock: clock, streams: [][]clockedEvent{
		{{event: doneMessage(&protocol.AssistantMessage{StopReason: protocol.StopReasonToolUse, ToolCalls: []protocol.ToolCall{call}})}},
		{{event: doneMessage(&protocol.AssistantMessage{Text: "done", StopReason: protocol.StopReasonStop})}},
	}}
	store, err := sessions.CreateStore(t.TempDir(), "/work/proj", sessions.StoreOptions{})
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	turn := Turn{
		Request:  turnRequest(),
		Stream:   script.stream,
		Store:    store,
		UserText: "q",
		Now:      clock.Now,
		Borrow: func(context.Context, io.Writer) (ModelTool, func(), error) {
			return &clockedTool{clock: clock, delay: 2 * time.Second, name: "calc"}, func() {}, nil
		},
	}

	if _, err := RunTurn(context.Background(), &turn, nil); err != nil {
		t.Fatalf("RunTurn() error = %v", err)
	}

	entries := store.Entries()
	if len(entries) != 4 {
		t.Fatalf("entries = %d, want 4", len(entries))
	}
	if entries[2].Message.Role != protocol.RoleTool {
		t.Fatalf("entry 2 role = %q, want tool", entries[2].Message.Role)
	}
	if entries[2].ToolMs != 2000 {
		t.Fatalf("tool duration = %d, want 2000", entries[2].ToolMs)
	}
}
