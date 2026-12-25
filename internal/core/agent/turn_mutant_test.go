package agent

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"testing"

	"github.com/bluespada/ox/internal/schema/events"
	"github.com/bluespada/ox/internal/schema/events/payload"
	"github.com/bluespada/ox/internal/schema/transport"
)

func TestShouldReuseSeqAcrossTurnsWhenSeqGiven(t *testing.T) {
	seq := &Seq{}
	script := &streamScript{events: [][]transport.Event{
		{doneMessage(&transport.AssistantMessage{StopReason: transport.StopReasonStop})},
		{doneMessage(&transport.AssistantMessage{StopReason: transport.StopReasonStop})},
	}}
	var first, second []payload.TurnEvent
	turn := Turn{Request: turnRequest(), Stream: script.stream, Seq: seq, Emit: func(ev payload.TurnEvent) { first = append(first, ev) }}
	if _, err := RunTurn(context.Background(), turn, nil); err != nil {
		t.Fatalf("first RunTurn() error = %v", err)
	}
	turn.Emit = func(ev payload.TurnEvent) { second = append(second, ev) }
	if _, err := RunTurn(context.Background(), turn, nil); err != nil {
		t.Fatalf("second RunTurn() error = %v", err)
	}
	if len(second) == 0 || second[0].Seq != uint64(len(first)+1) {
		t.Fatalf("second first seq = %+v, want %d", second, len(first)+1)
	}
}

func TestShouldSkipEmptyTextDeltaWhenPublishing(t *testing.T) {
	script := &streamScript{events: [][]transport.Event{{
		{Type: events.EventTextDelta, Delta: ""},
		doneMessage(&transport.AssistantMessage{StopReason: transport.StopReasonStop}),
	}}}
	var got []payload.TurnEvent
	turn := Turn{Request: turnRequest(), Stream: script.stream, Emit: func(ev payload.TurnEvent) { got = append(got, ev) }}
	if _, err := RunTurn(context.Background(), turn, nil); err != nil {
		t.Fatalf("RunTurn() error = %v", err)
	}
	for _, ev := range got {
		if ev.Type == events.EventTextDelta {
			t.Fatalf("published %+v for empty delta, want none", ev)
		}
	}
}

func TestShouldSkipToolEventWhenToolCallNil(t *testing.T) {
	script := &streamScript{events: [][]transport.Event{{
		{Type: events.EventToolCallEnd},
		doneMessage(&transport.AssistantMessage{StopReason: transport.StopReasonStop}),
	}}}
	var got []payload.TurnEvent
	turn := Turn{Request: turnRequest(), Stream: script.stream, Emit: func(ev payload.TurnEvent) { got = append(got, ev) }}
	if _, err := RunTurn(context.Background(), turn, nil); err != nil {
		t.Fatalf("RunTurn() error = %v", err)
	}
	for _, ev := range got {
		if ev.Type == events.EventToolCallEnd {
			t.Fatalf("published %+v for nil tool call, want none", ev)
		}
	}
}

func TestShouldAbortTurnWhenOutputTextFails(t *testing.T) {
	script := &streamScript{events: [][]transport.Event{{
		{Type: events.EventTextDelta, Delta: "hi"},
		doneMessage(&transport.AssistantMessage{Text: "hi", StopReason: transport.StopReasonStop}),
	}}}
	out := &failingOutput{err: errors.New("write failed")}
	turn := Turn{Request: turnRequest(), Stream: script.stream}
	if _, err := RunTurn(context.Background(), turn, out); err == nil {
		t.Fatal("RunTurn() error = nil, want write failed")
	}
}

func TestShouldAbortTurnWhenOutputToolStartFails(t *testing.T) {
	call := transport.ToolCall{ID: "c1", Name: "calc", Arguments: json.RawMessage("{}")}
	tool := &fakeTool{definition: transport.Tool{Name: "calc"}, results: []string{"42"}}
	script := &streamScript{events: [][]transport.Event{
		{doneMessage(&transport.AssistantMessage{StopReason: transport.StopReasonToolUse, ToolCalls: []transport.ToolCall{call}})},
	}}
	out := &failingOutput{err: errors.New("tool write failed")}
	turn := Turn{
		Request: turnRequest(),
		Stream:  script.stream,
		Borrow:  func(context.Context, io.Writer) (Tool, func(), error) { return tool, func() {}, nil },
	}
	if _, err := RunTurn(context.Background(), turn, out); err == nil {
		t.Fatal("RunTurn() error = nil, want tool write failed")
	}
}

func TestShouldReleaseToolWhenOutputFails(t *testing.T) {
	call := transport.ToolCall{ID: "c1", Name: "calc", Arguments: json.RawMessage("{}")}
	tool := &fakeTool{definition: transport.Tool{Name: "calc"}, results: []string{"42"}}
	script := &streamScript{events: [][]transport.Event{
		{doneMessage(&transport.AssistantMessage{StopReason: transport.StopReasonToolUse, ToolCalls: []transport.ToolCall{call}})},
	}}
	released := 0
	out := &failingOutput{err: errors.New("tool write failed")}
	turn := Turn{
		Request: turnRequest(),
		Stream:  script.stream,
		Borrow:  func(context.Context, io.Writer) (Tool, func(), error) { return tool, func() { released++ }, nil },
	}
	if _, err := RunTurn(context.Background(), turn, out); err == nil {
		t.Fatal("RunTurn() error = nil, want tool write failed")
	}
	if released != 1 {
		t.Fatalf("released = %d, want 1", released)
	}
}

func TestShouldPublishToolCanceledWhenToolReturnsContextCanceled(t *testing.T) {
	call := transport.ToolCall{ID: "c1", Name: "calc", Arguments: json.RawMessage("{}")}
	tool := &fakeTool{definition: transport.Tool{Name: "calc"}, err: context.Canceled}
	script := &streamScript{events: [][]transport.Event{
		{doneMessage(&transport.AssistantMessage{StopReason: transport.StopReasonToolUse, ToolCalls: []transport.ToolCall{call}})},
		{doneMessage(&transport.AssistantMessage{StopReason: transport.StopReasonStop})},
	}}
	var got []payload.TurnEvent
	out := &recordingOutput{}
	turn := Turn{
		Request: turnRequest(),
		Stream:  script.stream,
		Borrow:  func(context.Context, io.Writer) (Tool, func(), error) { return tool, func() {}, nil },
		Emit:    func(ev payload.TurnEvent) { got = append(got, ev) },
	}
	if _, err := RunTurn(context.Background(), turn, out); err != nil {
		t.Fatalf("RunTurn() error = %v", err)
	}
	found := false
	for _, ev := range got {
		if ev.Type == events.EventToolCallCanceled && ev.Name == "calc" {
			found = true
		}
	}
	if !found {
		t.Fatalf("published events = %+v, want tool call canceled calc", got)
	}
}

type failingOutput struct{ err error }

func (o *failingOutput) Text(string) error                    { return o.err }
func (o *failingOutput) Newline() error                       { return nil }
func (o *failingOutput) ToolStart(string, string) error       { return o.err }
func (o *failingOutput) ToolEnd(string, string, string) error { return o.err }
func (o *failingOutput) ToolCancel(string) error              { return o.err }
func (o *failingOutput) Writer() io.Writer                    { return io.Discard }
