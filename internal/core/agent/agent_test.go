package agent

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"testing"

	"github.com/bluespada/ox/internal/schema/events"
	"github.com/bluespada/ox/internal/schema/transport"
)

type fakeStream struct {
	events []transport.Event
	next   int
	closed bool
}

func (s *fakeStream) Next() (transport.Event, error) {
	if s.next >= len(s.events) {
		return transport.Event{}, io.EOF
	}
	ev := s.events[s.next]
	s.next++
	return ev, nil
}

func (s *fakeStream) Close() error {
	s.closed = true
	return nil
}

type streamScript struct {
	events   [][]transport.Event
	requests []transport.Request
	streams  []*fakeStream
	err      error
}

func (s *streamScript) stream(_ context.Context, req *transport.Request) (transport.Stream, error) {
	copied := *req
	copied.Messages = append([]transport.Message(nil), req.Messages...)
	s.requests = append(s.requests, copied)
	if s.err != nil {
		return nil, s.err
	}
	index := len(s.streams)
	if index >= len(s.events) {
		return nil, errors.New("unexpected provider request")
	}
	stream := &fakeStream{events: s.events[index]}
	s.streams = append(s.streams, stream)
	return stream, nil
}

type fakeTool struct {
	definition transport.Tool
	results    []string
	arguments  []string
	err        error
}

func (t *fakeTool) Definition() transport.Tool { return t.definition }

func (t *fakeTool) Call(_ context.Context, arguments json.RawMessage) (string, error) {
	t.arguments = append(t.arguments, string(arguments))
	if t.err != nil {
		return "", t.err
	}
	index := len(t.arguments) - 1
	if index >= len(t.results) {
		return "", nil
	}
	return t.results[index], nil
}

func doneMessage(msg *transport.AssistantMessage) transport.Event {
	return transport.Event{Type: events.EventDone, Message: msg}
}

func TestShouldReturnAssistantStepWhenModelRepliesWithoutToolCalls(t *testing.T) {
	script := &streamScript{events: [][]transport.Event{{
		{Type: events.EventTextDelta, Delta: "hello"},
		doneMessage(&transport.AssistantMessage{
			Model:      "m",
			Text:       "hello",
			StopReason: transport.StopReasonStop,
			Usage:      transport.Usage{Input: 1, Output: 2, TotalTokens: 3},
		}),
	}}}
	base := &transport.Request{
		Model:    transport.Model{ID: "m"},
		Messages: []transport.Message{{Role: transport.RoleUser, Text: "hi"}},
	}

	steps, err := New("", Options{}).Run(context.Background(), script.stream, base, nil)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	want := []Step{{
		Message:    transport.Message{Role: transport.RoleAssistant, Text: "hello"},
		Model:      "m",
		StopReason: transport.StopReasonStop,
		Usage:      &transport.Usage{Input: 1, Output: 2, TotalTokens: 3},
	}}
	if !reflect.DeepEqual(steps, want) {
		t.Errorf("steps = %#v, want %#v", steps, want)
	}
	if len(script.requests) != 1 {
		t.Fatalf("provider requests = %d, want 1", len(script.requests))
	}
	if !reflect.DeepEqual(script.requests[0].Messages, base.Messages) {
		t.Errorf("request messages = %#v, want %#v", script.requests[0].Messages, base.Messages)
	}
	if script.requests[0].Tools != nil {
		t.Errorf("request tools = %#v, want nil", script.requests[0].Tools)
	}
}

func TestShouldKeepBaseRequestFieldsWhenRequestingFollowUp(t *testing.T) {
	script := &streamScript{events: [][]transport.Event{
		{doneMessage(&transport.AssistantMessage{
			Model:      "m",
			StopReason: transport.StopReasonToolUse,
			ToolCalls: []transport.ToolCall{{
				ID:        "c1",
				Name:      "codemode",
				Arguments: json.RawMessage(`{"code":"1","status":"s"}`),
			}},
		})},
		{doneMessage(&transport.AssistantMessage{Model: "m", Text: "done", StopReason: transport.StopReasonStop})},
	}}
	base := &transport.Request{
		Model:    transport.Model{ID: "m", MaxOutput: 42, Reasoning: true},
		System:   "sys",
		Effort:   "high",
		Messages: []transport.Message{{Role: transport.RoleUser, Text: "hi"}},
	}
	a := New("", Options{Tools: []Tool{&fakeTool{definition: transport.Tool{Name: "codemode"}}}})

	if _, err := a.Run(context.Background(), script.stream, base, nil); err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if len(script.requests) != 2 {
		t.Fatalf("provider requests = %d, want 2", len(script.requests))
	}
	got := script.requests[1]
	if got.Model.ID != "m" || got.Model.MaxOutput != 42 || !got.Model.Reasoning || got.System != "sys" || got.Effort != "high" {
		t.Errorf("follow-up request = %+v, want model m/42/true, system sys, effort high", got)
	}
	if len(base.Messages) != 1 || base.Tools != nil {
		t.Errorf("base request mutated: messages = %#v, tools = %#v", base.Messages, base.Tools)
	}
}

func TestShouldAdvertiseConfiguredToolDefinitionWhenToolConfigured(t *testing.T) {
	definition := transport.Tool{Name: "calc", Description: "Run calc.", Parameters: json.RawMessage(`{"type":"object"}`)}
	script := &streamScript{events: [][]transport.Event{{
		doneMessage(&transport.AssistantMessage{Text: "ok", StopReason: transport.StopReasonStop}),
	}}}
	base := &transport.Request{Messages: []transport.Message{{Role: transport.RoleUser, Text: "hi"}}}
	a := New("", Options{Tools: []Tool{&fakeTool{definition: definition}}})

	if _, err := a.Run(context.Background(), script.stream, base, nil); err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	want := []transport.Tool{{Name: "calc", Description: "Run calc.", Parameters: json.RawMessage(`{"type":"object"}`)}}
	if len(script.requests) != 1 || !reflect.DeepEqual(script.requests[0].Tools, want) {
		t.Fatalf("request tools = %#v, want %#v", script.requests[0].Tools, want)
	}
}

func TestShouldRunToolAndContinueWhenModelRequestsToolCall(t *testing.T) {
	call := transport.ToolCall{ID: "c1", Name: "codemode", Arguments: json.RawMessage(`{"code":"1+1","status":"math"}`)}
	tool := &fakeTool{definition: transport.Tool{Name: "codemode"}, results: []string{"42"}}
	script := &streamScript{events: [][]transport.Event{
		{
			{Type: events.EventToolCall, ToolCall: &call},
			doneMessage(&transport.AssistantMessage{
				Model:      "m",
				StopReason: transport.StopReasonToolUse,
				ToolCalls:  []transport.ToolCall{call},
			}),
		},
		{doneMessage(&transport.AssistantMessage{Model: "m", Text: "done", StopReason: transport.StopReasonStop})},
	}}
	base := &transport.Request{
		Model:    transport.Model{ID: "m"},
		Messages: []transport.Message{{Role: transport.RoleUser, Text: "hi"}},
	}
	a := New("", Options{Tools: []Tool{tool}})

	steps, err := a.Run(context.Background(), script.stream, base, nil)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	want := []Step{
		{
			Message:    transport.Message{Role: transport.RoleAssistant, ToolCalls: []transport.ToolCall{call}},
			Model:      "m",
			StopReason: transport.StopReasonToolUse,
			Usage:      &transport.Usage{},
		},
		{
			Message: transport.Message{Role: transport.RoleTool, ToolCallID: "c1", ToolName: "codemode", Text: "42"},
		},
		{
			Message:    transport.Message{Role: transport.RoleAssistant, Text: "done"},
			Model:      "m",
			StopReason: transport.StopReasonStop,
			Usage:      &transport.Usage{},
		},
	}
	if !reflect.DeepEqual(steps, want) {
		t.Errorf("steps = %#v, want %#v", steps, want)
	}
	if !reflect.DeepEqual(tool.arguments, []string{`{"code":"1+1","status":"math"}`}) {
		t.Errorf("tool arguments = %#v, want [{\"code\":\"1+1\",\"status\":\"math\"}]", tool.arguments)
	}
	if len(script.requests) != 2 {
		t.Fatalf("provider requests = %d, want 2", len(script.requests))
	}
	wantMessages := []transport.Message{
		{Role: transport.RoleUser, Text: "hi"},
		{Role: transport.RoleAssistant, ToolCalls: []transport.ToolCall{call}},
		{Role: transport.RoleTool, ToolCallID: "c1", ToolName: "codemode", Text: "42"},
	}
	if !reflect.DeepEqual(script.requests[1].Messages, wantMessages) {
		t.Errorf("follow-up messages = %#v, want %#v", script.requests[1].Messages, wantMessages)
	}
}

func TestShouldEmitToolCallStartAndEndEventsWhenToolRuns(t *testing.T) {
	call := transport.ToolCall{ID: "c1", Name: "calc", Arguments: json.RawMessage(`{"n":1}`)}
	tool := &fakeTool{definition: transport.Tool{Name: "calc"}, results: []string{"42"}}
	script := &streamScript{events: [][]transport.Event{
		{doneMessage(&transport.AssistantMessage{StopReason: transport.StopReasonToolUse, ToolCalls: []transport.ToolCall{call}})},
		{doneMessage(&transport.AssistantMessage{Text: "done", StopReason: transport.StopReasonStop})},
	}}
	base := &transport.Request{Messages: []transport.Message{{Role: transport.RoleUser, Text: "hi"}}}
	var observed []transport.Event

	steps, err := New("", Options{Tools: []Tool{tool}}).Run(context.Background(), script.stream, base, func(ev transport.Event) error {
		observed = append(observed, ev)
		return nil
	})
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if len(steps) != 3 {
		t.Fatalf("steps = %d, want 3", len(steps))
	}
	if len(observed) != 4 {
		t.Fatalf("observed events = %d, want 4", len(observed))
	}
	start := observed[1]
	if start.Type != events.EventToolCallStart || start.ToolCall == nil || start.ToolCall.ID != "c1" || start.ToolCall.Name != "calc" {
		t.Errorf("event 1 = %#v, want tool_call_start c1 calc", start)
	}
	end := observed[2]
	if end.Type != events.EventToolCallEnd || end.ToolCall == nil || end.ToolCall.ID != "c1" || end.Result != "42" || end.Error != "" {
		t.Errorf("event 2 = %#v, want tool_call_end c1 with result 42", end)
	}
}

func TestShouldEmitToolCallEndErrorWhenToolFails(t *testing.T) {
	call := transport.ToolCall{ID: "c1", Name: "calc", Arguments: json.RawMessage(`{}`)}
	tool := &fakeTool{definition: transport.Tool{Name: "calc"}, err: errors.New("boom")}
	script := &streamScript{events: [][]transport.Event{
		{doneMessage(&transport.AssistantMessage{StopReason: transport.StopReasonToolUse, ToolCalls: []transport.ToolCall{call}})},
		{doneMessage(&transport.AssistantMessage{Text: "done", StopReason: transport.StopReasonStop})},
	}}
	base := &transport.Request{Messages: []transport.Message{{Role: transport.RoleUser, Text: "hi"}}}
	var observed []transport.Event

	if _, err := New("", Options{Tools: []Tool{tool}}).Run(context.Background(), script.stream, base, func(ev transport.Event) error {
		observed = append(observed, ev)
		return nil
	}); err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if len(observed) != 4 {
		t.Fatalf("observed events = %d, want 4", len(observed))
	}
	end := observed[2]
	if end.Type != events.EventToolCallEnd || end.ToolCall == nil || end.ToolCall.ID != "c1" || end.Result != "" || end.Error != "boom" {
		t.Errorf("event 2 = %#v, want tool_call_end c1 with error boom", end)
	}
}

func TestShouldRunEveryToolCallWhenModelRequestsMultiple(t *testing.T) {
	tool := &fakeTool{
		definition: transport.Tool{Name: "calc"},
		results:    []string{"2", "3"},
	}
	calls := []transport.ToolCall{
		{ID: "a", Name: "calc", Arguments: json.RawMessage(`{"n":1}`)},
		{ID: "b", Name: "calc", Arguments: json.RawMessage(`{"n":2}`)},
	}
	script := &streamScript{events: [][]transport.Event{
		{doneMessage(&transport.AssistantMessage{StopReason: transport.StopReasonToolUse, ToolCalls: calls})},
		{doneMessage(&transport.AssistantMessage{Text: "done", StopReason: transport.StopReasonStop})},
	}}
	base := &transport.Request{Messages: []transport.Message{{Role: transport.RoleUser, Text: "hi"}}}

	steps, err := New("", Options{Tools: []Tool{tool}}).Run(context.Background(), script.stream, base, nil)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if len(steps) != 4 {
		t.Fatalf("steps = %d, want 4", len(steps))
	}
	if !reflect.DeepEqual(steps[1].Message, transport.Message{Role: transport.RoleTool, ToolCallID: "a", ToolName: "calc", Text: "2"}) {
		t.Errorf("step 1 message = %#v, want tool a with 2", steps[1].Message)
	}
	if !reflect.DeepEqual(steps[2].Message, transport.Message{Role: transport.RoleTool, ToolCallID: "b", ToolName: "calc", Text: "3"}) {
		t.Errorf("step 2 message = %#v, want tool b with 3", steps[2].Message)
	}
	if !reflect.DeepEqual(tool.arguments, []string{`{"n":1}`, `{"n":2}`}) {
		t.Errorf("tool arguments = %#v, want [{\"n\":1} {\"n\":2}]", tool.arguments)
	}
}

func TestShouldMarkToolResultWhenToolFails(t *testing.T) {
	tool := &fakeTool{definition: transport.Tool{Name: "calc"}, err: errors.New("boom")}
	call := transport.ToolCall{ID: "a", Name: "calc", Arguments: json.RawMessage(`{}`)}
	script := &streamScript{events: [][]transport.Event{
		{doneMessage(&transport.AssistantMessage{StopReason: transport.StopReasonToolUse, ToolCalls: []transport.ToolCall{call}})},
		{doneMessage(&transport.AssistantMessage{Text: "recovered", StopReason: transport.StopReasonStop})},
	}}
	base := &transport.Request{Messages: []transport.Message{{Role: transport.RoleUser, Text: "hi"}}}

	steps, err := New("", Options{Tools: []Tool{tool}}).Run(context.Background(), script.stream, base, nil)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if len(steps) != 3 {
		t.Fatalf("steps = %d, want 3", len(steps))
	}
	want := transport.Message{Role: transport.RoleTool, ToolCallID: "a", ToolName: "calc", Text: "boom", IsError: true}
	if !reflect.DeepEqual(steps[1].Message, want) {
		t.Errorf("tool step = %#v, want %#v", steps[1].Message, want)
	}
	if steps[2].Message.Text != "recovered" {
		t.Errorf("final text = %q, want recovered", steps[2].Message.Text)
	}
}

func TestShouldMarkToolResultWhenToolUnknown(t *testing.T) {
	call := transport.ToolCall{ID: "c1", Name: "missing", Arguments: json.RawMessage(`{}`)}
	script := &streamScript{events: [][]transport.Event{
		{doneMessage(&transport.AssistantMessage{StopReason: transport.StopReasonToolUse, ToolCalls: []transport.ToolCall{call}})},
		{doneMessage(&transport.AssistantMessage{Text: "done", StopReason: transport.StopReasonStop})},
	}}
	base := &transport.Request{Messages: []transport.Message{{Role: transport.RoleUser, Text: "hi"}}}

	steps, err := New("", Options{}).Run(context.Background(), script.stream, base, nil)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	want := transport.Message{
		Role:       transport.RoleTool,
		ToolCallID: "c1",
		ToolName:   "missing",
		Text:       `agent: unknown tool: "missing"`,
		IsError:    true,
	}
	if len(steps) != 3 || !reflect.DeepEqual(steps[1].Message, want) {
		t.Fatalf("tool step = %#v, want %#v", steps, want)
	}
}

func TestShouldReturnIncompleteErrorWhenStreamEndsWithoutDone(t *testing.T) {
	script := &streamScript{events: [][]transport.Event{{
		{Type: events.EventTextDelta, Delta: "partial"},
	}}}
	base := &transport.Request{Messages: []transport.Message{{Role: transport.RoleUser, Text: "hi"}}}

	steps, err := New("", Options{}).Run(context.Background(), script.stream, base, nil)
	if !errors.Is(err, transport.ErrStreamIncomplete) {
		t.Fatalf("Run() error = %v, want ErrStreamIncomplete", err)
	}
	if steps != nil {
		t.Errorf("steps = %#v, want nil", steps)
	}
	if len(script.streams) != 1 {
		t.Fatalf("opened streams = %d, want 1", len(script.streams))
	}
	if !script.streams[0].closed {
		t.Error("stream closed = false, want true")
	}
}

func TestShouldCloseStreamWhenResponseCompletes(t *testing.T) {
	script := &streamScript{events: [][]transport.Event{{
		doneMessage(&transport.AssistantMessage{Text: "ok", StopReason: transport.StopReasonStop}),
	}}}
	base := &transport.Request{Messages: []transport.Message{{Role: transport.RoleUser, Text: "hi"}}}

	if _, err := New("", Options{}).Run(context.Background(), script.stream, base, nil); err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if len(script.streams) != 1 {
		t.Fatalf("opened streams = %d, want 1", len(script.streams))
	}
	if !script.streams[0].closed {
		t.Error("stream closed = false, want true")
	}
}

func TestShouldReturnEventErrorWhenStreamEmitsError(t *testing.T) {
	script := &streamScript{events: [][]transport.Event{{
		{Type: events.EventError, Error: "boom"},
	}}}
	base := &transport.Request{Messages: []transport.Message{{Role: transport.RoleUser, Text: "hi"}}}

	steps, err := New("", Options{}).Run(context.Background(), script.stream, base, nil)
	if err == nil || err.Error() != "boom" {
		t.Fatalf("Run() error = %v, want boom", err)
	}
	if steps != nil {
		t.Errorf("steps = %#v, want nil", steps)
	}
}

func TestShouldReturnResponseErrorWhenDoneMessageStopsWithError(t *testing.T) {
	script := &streamScript{events: [][]transport.Event{{
		doneMessage(&transport.AssistantMessage{StopReason: transport.StopReasonError, Error: "bad"}),
	}}}
	base := &transport.Request{Messages: []transport.Message{{Role: transport.RoleUser, Text: "hi"}}}

	steps, err := New("", Options{}).Run(context.Background(), script.stream, base, nil)
	if err == nil || err.Error() != "bad" {
		t.Fatalf("Run() error = %v, want bad", err)
	}
	if steps != nil {
		t.Errorf("steps = %#v, want nil", steps)
	}
}

func TestShouldReturnIncompleteErrorWhenDoneMessageStopsWithErrorAndNoMessage(t *testing.T) {
	script := &streamScript{events: [][]transport.Event{{
		doneMessage(&transport.AssistantMessage{StopReason: transport.StopReasonError}),
	}}}
	base := &transport.Request{Messages: []transport.Message{{Role: transport.RoleUser, Text: "hi"}}}

	steps, err := New("", Options{}).Run(context.Background(), script.stream, base, nil)
	if !errors.Is(err, transport.ErrStreamIncomplete) {
		t.Fatalf("Run() error = %v, want ErrStreamIncomplete", err)
	}
	if steps != nil {
		t.Errorf("steps = %#v, want nil", steps)
	}
}

func TestShouldReturnStreamErrorWhenStreamCannotOpen(t *testing.T) {
	streamErr := errors.New("open failed")
	script := &streamScript{err: streamErr}
	base := &transport.Request{Messages: []transport.Message{{Role: transport.RoleUser, Text: "hi"}}}

	steps, err := New("", Options{}).Run(context.Background(), script.stream, base, nil)
	if !errors.Is(err, streamErr) {
		t.Fatalf("Run() error = %v, want open failed", err)
	}
	if steps != nil {
		t.Errorf("steps = %#v, want nil", steps)
	}
}

func TestShouldReturnContextErrorWhenContextCanceled(t *testing.T) {
	script := &streamScript{events: [][]transport.Event{{
		doneMessage(&transport.AssistantMessage{Text: "ok", StopReason: transport.StopReasonStop}),
	}}}
	base := &transport.Request{Messages: []transport.Message{{Role: transport.RoleUser, Text: "hi"}}}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	steps, err := New("", Options{}).Run(ctx, script.stream, base, nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Run() error = %v, want context.Canceled", err)
	}
	if steps != nil {
		t.Errorf("steps = %#v, want nil", steps)
	}
	if len(script.requests) != 0 {
		t.Errorf("provider requests = %d, want 0", len(script.requests))
	}
}

func TestShouldObserveStreamEventsWhenEventsArrive(t *testing.T) {
	script := &streamScript{events: [][]transport.Event{{
		{Type: events.EventTextDelta, Delta: "a"},
		{Type: events.EventTextDelta, Delta: "b"},
		doneMessage(&transport.AssistantMessage{Text: "ab", StopReason: transport.StopReasonStop}),
	}}}
	base := &transport.Request{Messages: []transport.Message{{Role: transport.RoleUser, Text: "hi"}}}
	var observed []transport.Event

	if _, err := New("", Options{}).Run(context.Background(), script.stream, base, func(ev transport.Event) error {
		observed = append(observed, ev)
		return nil
	}); err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if len(observed) != 3 {
		t.Fatalf("observed events = %d, want 3", len(observed))
	}
	if observed[0].Type != events.EventTextDelta || observed[0].Delta != "a" {
		t.Errorf("event 0 = %#v, want text delta a", observed[0])
	}
	if observed[1].Type != events.EventTextDelta || observed[1].Delta != "b" {
		t.Errorf("event 1 = %#v, want text delta b", observed[1])
	}
	if observed[2].Type != events.EventDone {
		t.Errorf("event 2 = %#v, want done", observed[2])
	}
}

func TestShouldReturnEventHandlerErrorWhenCallbackFails(t *testing.T) {
	script := &streamScript{events: [][]transport.Event{{
		{Type: events.EventTextDelta, Delta: "a"},
		doneMessage(&transport.AssistantMessage{Text: "a", StopReason: transport.StopReasonStop}),
	}}}
	base := &transport.Request{Messages: []transport.Message{{Role: transport.RoleUser, Text: "hi"}}}
	writeErr := errors.New("write failed")

	steps, err := New("", Options{}).Run(context.Background(), script.stream, base, func(transport.Event) error {
		return writeErr
	})
	if !errors.Is(err, writeErr) {
		t.Fatalf("Run() error = %v, want write failed", err)
	}
	if steps != nil {
		t.Errorf("steps = %#v, want nil", steps)
	}
	if len(script.streams) != 1 {
		t.Fatalf("opened streams = %d, want 1", len(script.streams))
	}
	if !script.streams[0].closed {
		t.Error("stream closed = false, want true")
	}
}

func TestShouldUseRequestModelWhenResponseModelEmpty(t *testing.T) {
	script := &streamScript{events: [][]transport.Event{{
		doneMessage(&transport.AssistantMessage{Text: "ok", StopReason: transport.StopReasonStop}),
	}}}
	base := &transport.Request{
		Model:    transport.Model{ID: "m"},
		Messages: []transport.Message{{Role: transport.RoleUser, Text: "hi"}},
	}

	steps, err := New("", Options{}).Run(context.Background(), script.stream, base, nil)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if len(steps) != 1 || steps[0].Model != "m" {
		t.Fatalf("steps = %#v, want model m", steps)
	}
}

func TestShouldObserveEachCompletedStepWhenOnStepSet(t *testing.T) {
	call := transport.ToolCall{ID: "c1", Name: "calc", Arguments: json.RawMessage(`{"n":1}`)}
	tool := &fakeTool{definition: transport.Tool{Name: "calc"}, results: []string{"42"}}
	script := &streamScript{events: [][]transport.Event{
		{doneMessage(&transport.AssistantMessage{StopReason: transport.StopReasonToolUse, ToolCalls: []transport.ToolCall{call}})},
		{doneMessage(&transport.AssistantMessage{Text: "done", StopReason: transport.StopReasonStop})},
	}}
	base := &transport.Request{Messages: []transport.Message{{Role: transport.RoleUser, Text: "hi"}}}
	var observed []Step

	_, err := New("", Options{Tools: []Tool{tool}, OnStep: func(step Step) error {
		observed = append(observed, step)
		return nil
	}}).Run(context.Background(), script.stream, base, nil)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if len(observed) != 3 {
		t.Fatalf("observed steps = %d, want 3", len(observed))
	}
	if observed[0].Message.Role != transport.RoleAssistant || len(observed[0].Message.ToolCalls) != 1 {
		t.Errorf("step 0 = %+v, want assistant tool call", observed[0].Message)
	}
	if !reflect.DeepEqual(observed[1].Message, transport.Message{Role: transport.RoleTool, ToolCallID: "c1", ToolName: "calc", Text: "42"}) {
		t.Errorf("step 1 = %+v, want tool result 42", observed[1].Message)
	}
	if observed[2].Message.Text != "done" || observed[2].StopReason != transport.StopReasonStop {
		t.Errorf("step 2 = %+v, want done with stop reason", observed[2])
	}
}

func TestShouldAbortToolCallWhenOnStepFails(t *testing.T) {
	call := transport.ToolCall{ID: "c1", Name: "calc", Arguments: json.RawMessage(`{"n":1}`)}
	tool := &fakeTool{definition: transport.Tool{Name: "calc"}, results: []string{"42"}}
	script := &streamScript{events: [][]transport.Event{
		{doneMessage(&transport.AssistantMessage{StopReason: transport.StopReasonToolUse, ToolCalls: []transport.ToolCall{call}})},
	}}
	base := &transport.Request{Messages: []transport.Message{{Role: transport.RoleUser, Text: "hi"}}}
	boom := errors.New("stage failed")

	steps, err := New("", Options{Tools: []Tool{tool}, OnStep: func(Step) error {
		return boom
	}}).Run(context.Background(), script.stream, base, nil)
	if !errors.Is(err, boom) {
		t.Fatalf("Run() error = %v, want stage failed", err)
	}
	if steps != nil {
		t.Errorf("steps = %#v, want nil", steps)
	}
	if len(tool.arguments) != 0 {
		t.Errorf("tool arguments = %#v, want none", tool.arguments)
	}
}

func TestShouldEmitToolCallCanceledWhenToolStopsOnCancel(t *testing.T) {
	call := transport.ToolCall{ID: "c1", Name: "calc", Arguments: json.RawMessage(`{}`)}
	tool := &fakeTool{definition: transport.Tool{Name: "calc"}, err: context.Canceled}
	script := &streamScript{events: [][]transport.Event{
		{doneMessage(&transport.AssistantMessage{StopReason: transport.StopReasonToolUse, ToolCalls: []transport.ToolCall{call}})},
		{doneMessage(&transport.AssistantMessage{Text: "done", StopReason: transport.StopReasonStop})},
	}}
	base := &transport.Request{Messages: []transport.Message{{Role: transport.RoleUser, Text: "hi"}}}
	var observed []transport.Event

	if _, err := New("", Options{Tools: []Tool{tool}}).Run(context.Background(), script.stream, base, func(ev transport.Event) error {
		observed = append(observed, ev)
		return nil
	}); err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if len(observed) != 4 {
		t.Fatalf("observed events = %d, want 4", len(observed))
	}
	canceled := observed[2]
	if canceled.Type != events.EventToolCallCanceled || canceled.ToolCall == nil || canceled.ToolCall.ID != "c1" {
		t.Errorf("event 2 = %#v, want tool_call_canceled c1", canceled)
	}
}
