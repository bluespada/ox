package agent

import (
	"context"
	"errors"
	"io"
	"reflect"
	"sync"
	"testing"

	"github.com/bluespada/ox/internal/protocol"
)

// gateStream blocks in Next until release is closed, so a test can queue a
// message while the reply streams.
type gateStream struct {
	release chan struct{}
	sent    bool
}

func (s *gateStream) Next() (protocol.Event, error) {
	if s.sent {
		return protocol.Event{}, io.EOF
	}
	<-s.release
	s.sent = true
	return protocol.Event{Type: protocol.EventDone, Message: &protocol.AssistantMessage{
		Text:       "first reply",
		StopReason: protocol.StopReasonStop,
	}}, nil
}

func (s *gateStream) Close() error { return nil }

// recordingScript streams responses and records every request, signalling
// each stream start on started.
type recordingScript struct {
	mu       sync.Mutex
	requests []protocol.Request
	started  chan struct{}
	release  chan struct{}
	first    bool
}

func (s *recordingScript) stream(_ context.Context, req *protocol.Request) (protocol.Stream, error) {
	s.mu.Lock()
	copied := *req
	copied.Messages = append([]protocol.Message(nil), req.Messages...)
	s.requests = append(s.requests, copied)
	first := !s.first
	s.first = true
	s.mu.Unlock()
	if first {
		go func() { s.started <- struct{}{} }()
		return &gateStream{release: s.release}, nil
	}
	return &fakeStream{events: []protocol.Event{
		doneMessage(&protocol.AssistantMessage{Text: "steered", StopReason: protocol.StopReasonStop}),
	}}, nil
}

func (s *recordingScript) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.requests)
}

func (s *recordingScript) request(i int) protocol.Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.requests[i]
}

func TestShouldInjectSteeringBeforeNextRequestWhenQueuedDuringReply(t *testing.T) {
	steering := NewQueue(QueueOneAtATime, 0, 0, 0)
	script := &recordingScript{started: make(chan struct{}, 1), release: make(chan struct{})}
	base := &protocol.Request{Messages: []protocol.Message{{Role: protocol.RoleUser, Text: "hi"}}}
	done := make(chan error, 1)
	go func() {
		_, err := New("", &Options{Steering: steering}).Run(context.Background(), script.stream, base, nil)
		done <- err
	}()
	<-script.started
	_ = steering.Enqueue("change course")
	close(script.release)
	if err := <-done; err != nil {
		t.Fatalf("Run error = %v", err)
	}
	if n := script.count(); n != 2 {
		t.Fatalf("requests = %d, want 2", n)
	}
	got := script.request(1).Messages
	if len(got) != 3 {
		t.Fatalf("second request messages = %+v, want user, assistant, steer", got)
	}
	if got[1].Role != protocol.RoleAssistant || got[1].Text != "first reply" || got[2].Role != protocol.RoleUser || got[2].Text != "change course" {
		t.Fatalf("second request messages = %+v, want assistant reply then user steer", got)
	}
}

func TestShouldInjectSteeringAfterToolResultsWhenQueuedDuringTools(t *testing.T) {
	steering := NewQueue(QueueOneAtATime, 0, 0, 0)
	call := protocol.ToolCall{ID: "c1", Name: "calc"}
	tool := &fakeTool{definition: protocol.ToolDefinition{Name: "calc"}, results: []string{"42"}}
	script := &streamScript{events: [][]protocol.Event{
		{doneMessage(&protocol.AssistantMessage{StopReason: protocol.StopReasonToolUse, ToolCalls: []protocol.ToolCall{call}})},
		{doneMessage(&protocol.AssistantMessage{Text: "done", StopReason: protocol.StopReasonStop})},
	}}
	base := &protocol.Request{Messages: []protocol.Message{{Role: protocol.RoleUser, Text: "hi"}}}
	onEvent := func(ev protocol.Event) error {
		if ev.Type == protocol.EventToolCallEnd {
			return steering.Enqueue("after tools")
		}
		return nil
	}
	if _, err := New("", &Options{Tools: []ModelTool{tool}, Steering: steering}).Run(context.Background(), script.stream, base, onEvent); err != nil {
		t.Fatalf("Run error = %v", err)
	}
	if len(script.requests) != 2 {
		t.Fatalf("requests = %d, want 2", len(script.requests))
	}
	got := script.requests[1].Messages
	if last := got[len(got)-1]; last.Role != protocol.RoleUser || last.Text != "after tools" {
		t.Fatalf("second request last message = %+v, want the steer after the tool result", last)
	}
	if prev := got[len(got)-2]; prev.Role != protocol.RoleTool || prev.Text != "42" {
		t.Fatalf("message before the steer = %+v, want the tool result", prev)
	}
}

func TestShouldNotCutStreamWhenSteeringQueuedDuringReply(t *testing.T) {
	steering := NewQueue(QueueOneAtATime, 0, 0, 0)
	script := &recordingScript{started: make(chan struct{}, 1), release: make(chan struct{})}
	base := &protocol.Request{Messages: []protocol.Message{{Role: protocol.RoleUser, Text: "hi"}}}
	done := make(chan error, 1)
	go func() {
		_, err := New("", &Options{Steering: steering}).Run(context.Background(), script.stream, base, nil)
		done <- err
	}()
	<-script.started
	_ = steering.Enqueue("change course")
	if n := script.count(); n != 1 {
		t.Fatalf("requests = %d while the reply streams, want 1 (steer must not cut the stream)", n)
	}
	close(script.release)
	if err := <-done; err != nil {
		t.Fatalf("Run error = %v", err)
	}
	got := script.request(1).Messages
	if got[1].Text != "first reply" {
		t.Fatalf("first reply = %q, want it recorded intact", got[1].Text)
	}
}

func TestShouldDeliverFollowUpAfterFinalReplyWhenQueued(t *testing.T) {
	followUp := NewQueue(QueueOneAtATime, 0, 0, 0)
	_ = followUp.Enqueue("then do this")
	script := &streamScript{events: [][]protocol.Event{
		{doneMessage(&protocol.AssistantMessage{Text: "first", StopReason: protocol.StopReasonStop})},
		{doneMessage(&protocol.AssistantMessage{Text: "second", StopReason: protocol.StopReasonStop})},
	}}
	base := &protocol.Request{Messages: []protocol.Message{{Role: protocol.RoleUser, Text: "hi"}}}

	if _, err := New("", &Options{FollowUp: followUp}).Run(context.Background(), script.stream, base, nil); err != nil {
		t.Fatalf("Run error = %v", err)
	}
	if len(script.requests) != 2 {
		t.Fatalf("requests = %d, want 2", len(script.requests))
	}
	got := script.requests[1].Messages[len(script.requests[1].Messages)-1]
	if got.Text != "then do this" {
		t.Fatalf("second request last message = %+v, want then do this", got)
	}
}

func TestShouldWaitToDeliverFollowUpUntilToolCallsFinish(t *testing.T) {
	followUp := NewQueue(QueueOneAtATime, 0, 0, 0)
	_ = followUp.Enqueue("after tools")
	call := protocol.ToolCall{ID: "c1", Name: "calc"}
	tool := &fakeTool{definition: protocol.ToolDefinition{Name: "calc"}, results: []string{"42"}}
	script := &streamScript{events: [][]protocol.Event{
		{doneMessage(&protocol.AssistantMessage{StopReason: protocol.StopReasonToolUse, ToolCalls: []protocol.ToolCall{call}})},
		{doneMessage(&protocol.AssistantMessage{Text: "tools done", StopReason: protocol.StopReasonStop})},
		{doneMessage(&protocol.AssistantMessage{Text: "after", StopReason: protocol.StopReasonStop})},
	}}
	base := &protocol.Request{Messages: []protocol.Message{{Role: protocol.RoleUser, Text: "hi"}}}

	if _, err := New("", &Options{Tools: []ModelTool{tool}, FollowUp: followUp}).Run(context.Background(), script.stream, base, nil); err != nil {
		t.Fatalf("Run error = %v", err)
	}
	if len(script.requests) != 3 {
		t.Fatalf("requests = %d, want 3", len(script.requests))
	}
	second := script.requests[1].Messages
	if second[len(second)-1].Role != protocol.RoleTool {
		t.Fatalf("second request last message = %+v, want the tool result", second[len(second)-1])
	}
}

func TestShouldReportDeliveredMessagesWhenDrained(t *testing.T) {
	followUp := NewQueue(QueueAll, 0, 0, 0)
	_ = followUp.Enqueue("one")
	_ = followUp.Enqueue("two")
	script := &streamScript{events: [][]protocol.Event{
		{doneMessage(&protocol.AssistantMessage{Text: "a", StopReason: protocol.StopReasonStop})},
		{doneMessage(&protocol.AssistantMessage{Text: "b", StopReason: protocol.StopReasonStop})},
	}}
	var modes, texts []string
	a := New("", &Options{FollowUp: followUp, OnDelivered: func(mode, text string) {
		modes = append(modes, mode)
		texts = append(texts, text)
	}})
	base := &protocol.Request{Messages: []protocol.Message{{Role: protocol.RoleUser, Text: "hi"}}}
	if _, err := a.Run(context.Background(), script.stream, base, nil); err != nil {
		t.Fatalf("Run error = %v", err)
	}
	if !reflect.DeepEqual(texts, []string{"one", "two"}) || !reflect.DeepEqual(modes, []string{"followup", "followup"}) {
		t.Fatalf("delivered = %v %v, want one two followup followup", modes, texts)
	}
}

func TestShouldReturnErrCanceledWhenCanceledMidTurn(t *testing.T) {
	var a *Agent
	stream := func(ctx context.Context, _ *protocol.Request) (protocol.Stream, error) {
		go a.Cancel()
		<-ctx.Done()
		return nil, ctx.Err()
	}
	a = New("", &Options{})
	base := &protocol.Request{Messages: []protocol.Message{{Role: protocol.RoleUser, Text: "hi"}}}
	_, err := a.Run(context.Background(), stream, base, nil)
	if !errors.Is(err, ErrCanceled) {
		t.Fatalf("Run error = %v, want ErrCanceled", err)
	}
}

func TestShouldReturnContextErrorWhenParentContextEnds(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	stream := func(ctx context.Context, _ *protocol.Request) (protocol.Stream, error) {
		go cancel()
		<-ctx.Done()
		return nil, ctx.Err()
	}
	base := &protocol.Request{Messages: []protocol.Message{{Role: protocol.RoleUser, Text: "hi"}}}
	_, err := New("", &Options{}).Run(ctx, stream, base, nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Run error = %v, want context.Canceled", err)
	}
}
