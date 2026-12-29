package agent

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"testing"

	"github.com/bluespada/ox/internal/protocol"
)

func TestShouldReuseSeqAcrossTurnsWhenSeqGiven(t *testing.T) {
	seq := &Seq{}
	script := &streamScript{events: [][]protocol.Event{
		{doneMessage(&protocol.AssistantMessage{StopReason: protocol.StopReasonStop})},
		{doneMessage(&protocol.AssistantMessage{StopReason: protocol.StopReasonStop})},
	}}
	var first, second []protocol.TurnEvent
	turn := Turn{Request: turnRequest(), Stream: script.stream, Seq: seq, Emit: func(ev protocol.TurnEvent) { first = append(first, ev) }}
	if _, err := RunTurn(context.Background(), &turn, nil); err != nil {
		t.Fatalf("first RunTurn() error = %v", err)
	}
	turn.Emit = func(ev protocol.TurnEvent) { second = append(second, ev) }
	if _, err := RunTurn(context.Background(), &turn, nil); err != nil {
		t.Fatalf("second RunTurn() error = %v", err)
	}
	if len(second) == 0 || second[0].Seq != uint64(len(first)+1) {
		t.Fatalf("second first seq = %+v, want %d", second, len(first)+1)
	}
}

func TestShouldSkipEmptyTextDeltaWhenPublishing(t *testing.T) {
	script := &streamScript{events: [][]protocol.Event{{
		{Type: protocol.EventTextDelta, Delta: ""},
		doneMessage(&protocol.AssistantMessage{StopReason: protocol.StopReasonStop}),
	}}}
	var got []protocol.TurnEvent
	turn := Turn{Request: turnRequest(), Stream: script.stream, Emit: func(ev protocol.TurnEvent) { got = append(got, ev) }}
	if _, err := RunTurn(context.Background(), &turn, nil); err != nil {
		t.Fatalf("RunTurn() error = %v", err)
	}
	for _, ev := range got {
		if ev.Topic == protocol.EventTextDelta {
			t.Fatalf("published %+v for empty delta, want none", ev)
		}
	}
}

func TestShouldSkipToolEventWhenToolCallNil(t *testing.T) {
	script := &streamScript{events: [][]protocol.Event{{
		{Type: protocol.EventToolCallEnd},
		doneMessage(&protocol.AssistantMessage{StopReason: protocol.StopReasonStop}),
	}}}
	var got []protocol.TurnEvent
	turn := Turn{Request: turnRequest(), Stream: script.stream, Emit: func(ev protocol.TurnEvent) { got = append(got, ev) }}
	if _, err := RunTurn(context.Background(), &turn, nil); err != nil {
		t.Fatalf("RunTurn() error = %v", err)
	}
	for _, ev := range got {
		if ev.Topic == protocol.EventToolCallEnd {
			t.Fatalf("published %+v for nil tool call, want none", ev)
		}
	}
}

func TestShouldAbortTurnWhenOutputTextFails(t *testing.T) {
	script := &streamScript{events: [][]protocol.Event{{
		{Type: protocol.EventTextDelta, Delta: "hi"},
		doneMessage(&protocol.AssistantMessage{Text: "hi", StopReason: protocol.StopReasonStop}),
	}}}
	out := &failingOutput{err: errors.New("write failed")}
	turn := Turn{Request: turnRequest(), Stream: script.stream}
	if _, err := RunTurn(context.Background(), &turn, out); err == nil {
		t.Fatal("RunTurn() error = nil, want write failed")
	}
}

func TestShouldAbortTurnWhenOutputToolStartFails(t *testing.T) {
	call := protocol.ToolCall{ID: "c1", Name: "calc", Arguments: json.RawMessage("{}")}
	tool := &fakeTool{definition: protocol.ToolDefinition{Name: "calc"}, results: []string{"42"}}
	script := &streamScript{events: [][]protocol.Event{
		{doneMessage(&protocol.AssistantMessage{StopReason: protocol.StopReasonToolUse, ToolCalls: []protocol.ToolCall{call}})},
	}}
	out := &failingOutput{err: errors.New("tool write failed")}
	turn := Turn{
		Request: turnRequest(),
		Stream:  script.stream,
		Borrow:  func(context.Context, io.Writer) (ModelTool, func(), error) { return tool, func() {}, nil },
	}
	if _, err := RunTurn(context.Background(), &turn, out); err == nil {
		t.Fatal("RunTurn() error = nil, want tool write failed")
	}
}

func TestShouldReleaseToolWhenOutputFails(t *testing.T) {
	call := protocol.ToolCall{ID: "c1", Name: "calc", Arguments: json.RawMessage("{}")}
	tool := &fakeTool{definition: protocol.ToolDefinition{Name: "calc"}, results: []string{"42"}}
	script := &streamScript{events: [][]protocol.Event{
		{doneMessage(&protocol.AssistantMessage{StopReason: protocol.StopReasonToolUse, ToolCalls: []protocol.ToolCall{call}})},
	}}
	released := 0
	out := &failingOutput{err: errors.New("tool write failed")}
	turn := Turn{
		Request: turnRequest(),
		Stream:  script.stream,
		Borrow:  func(context.Context, io.Writer) (ModelTool, func(), error) { return tool, func() { released++ }, nil },
	}
	if _, err := RunTurn(context.Background(), &turn, out); err == nil {
		t.Fatal("RunTurn() error = nil, want tool write failed")
	}
	if released != 1 {
		t.Fatalf("released = %d, want 1", released)
	}
}

func TestShouldPublishToolCanceledWhenToolReturnsContextCanceled(t *testing.T) {
	call := protocol.ToolCall{ID: "c1", Name: "calc", Arguments: json.RawMessage("{}")}
	tool := &fakeTool{definition: protocol.ToolDefinition{Name: "calc"}, err: context.Canceled}
	script := &streamScript{events: [][]protocol.Event{
		{doneMessage(&protocol.AssistantMessage{StopReason: protocol.StopReasonToolUse, ToolCalls: []protocol.ToolCall{call}})},
		{doneMessage(&protocol.AssistantMessage{StopReason: protocol.StopReasonStop})},
	}}
	var got []protocol.TurnEvent
	out := &recordingOutput{}
	turn := Turn{
		Request: turnRequest(),
		Stream:  script.stream,
		Borrow:  func(context.Context, io.Writer) (ModelTool, func(), error) { return tool, func() {}, nil },
		Emit:    func(ev protocol.TurnEvent) { got = append(got, ev) },
	}
	if _, err := RunTurn(context.Background(), &turn, out); err != nil {
		t.Fatalf("RunTurn() error = %v", err)
	}
	found := false
	for _, ev := range got {
		if ev.Topic == protocol.EventToolCallCanceled && ev.Name == "calc" {
			found = true
		}
	}
	if !found {
		t.Fatalf("published events = %+v, want tool call canceled calc", got)
	}
}

func TestShouldIgnoreReasoningDeltaEstimateWhenNoUsageArrives(t *testing.T) {
	script := &streamScript{events: [][]protocol.Event{{
		{Type: protocol.EventReasoningDelta, Delta: "thinking"},
		doneMessage(&protocol.AssistantMessage{Text: "done", StopReason: protocol.StopReasonStop}),
	}}}
	var got []protocol.TurnEvent
	turn := Turn{Request: turnRequest(), Stream: script.stream, Emit: func(ev protocol.TurnEvent) { got = append(got, ev) }}
	if _, err := RunTurn(context.Background(), &turn, nil); err != nil {
		t.Fatalf("RunTurn() error = %v", err)
	}
	found := false
	for _, ev := range got {
		if ev.Topic == protocol.TopicUsage && ev.UsageState != nil && ev.UsageState.Turn.Output == 2 {
			found = true
		}
	}
	if !found {
		t.Fatalf("published events = %+v, want a reasoning delta estimate of 2 output tokens", got)
	}
}

func TestShouldNotPublishUsageWhenDeltaEstimateDoesNotGrow(t *testing.T) {
	script := &streamScript{events: [][]protocol.Event{{
		{Type: protocol.EventTextDelta, Delta: "a"},
		{Type: protocol.EventTextDelta, Delta: "b"},
		{Type: protocol.EventTextDelta, Delta: "c"},
		doneMessage(&protocol.AssistantMessage{Text: "abc", StopReason: protocol.StopReasonStop}),
	}}}
	var got []protocol.TurnEvent
	turn := Turn{Request: turnRequest(), Stream: script.stream, Emit: func(ev protocol.TurnEvent) { got = append(got, ev) }}
	if _, err := RunTurn(context.Background(), &turn, nil); err != nil {
		t.Fatalf("RunTurn() error = %v", err)
	}
	usageEvents := 0
	for _, ev := range got {
		if ev.Topic == protocol.TopicUsage {
			usageEvents++
		}
	}
	if usageEvents != 1 {
		t.Fatalf("usage events = %d, want 1 (one estimate when the count first grew)", usageEvents)
	}
}

func BenchmarkRunTurnWithUsageDelta(b *testing.B) {
	stream := func(context.Context, *protocol.Request) (protocol.Stream, error) {
		return &fakeStream{events: []protocol.Event{
			{Type: protocol.EventTextDelta, Delta: "hello world"},
			{Type: protocol.EventUsage, Usage: &protocol.Usage{Input: 100, Output: 2}},
			doneMessage(&protocol.AssistantMessage{Text: "hello world", StopReason: protocol.StopReasonStop, Usage: protocol.Usage{Input: 100, Output: 2}}),
		}}, nil
	}
	turn := benchTurn(stream)
	b.ReportAllocs()
	for b.Loop() {
		if _, err := RunTurn(context.Background(), &turn, nil); err != nil {
			b.Fatalf("RunTurn() error = %v", err)
		}
	}
}

type failingOutput struct{ err error }

func (o *failingOutput) Text(string) error                    { return o.err }
func (o *failingOutput) Newline() error                       { return nil }
func (o *failingOutput) ToolStart(string, string) error       { return o.err }
func (o *failingOutput) ToolEnd(string, string, string) error { return o.err }
func (o *failingOutput) ToolCancel(string) error              { return o.err }
func (o *failingOutput) Writer() io.Writer                    { return io.Discard }
