package agent

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/bluespada/ox/internal/core/sessions"
	"github.com/bluespada/ox/internal/schema/events"
	"github.com/bluespada/ox/internal/schema/events/payload"
	"github.com/bluespada/ox/internal/schema/transport"
)

type recordingOutput struct {
	text   []string
	lines  []string
	writer io.Writer
}

func (o *recordingOutput) Text(delta string) error { o.text = append(o.text, delta); return nil }
func (o *recordingOutput) Newline() error          { o.lines = append(o.lines, ""); return nil }
func (o *recordingOutput) ToolStart(name, args string) error {
	o.lines = append(o.lines, "start:"+name+" "+args)
	return nil
}
func (o *recordingOutput) ToolEnd(name, result, errText string) error {
	o.lines = append(o.lines, "end:"+name+" "+result+" "+errText)
	return nil
}
func (o *recordingOutput) ToolCancel(name string) error {
	o.lines = append(o.lines, "cancel:"+name)
	return nil
}
func (o *recordingOutput) Writer() io.Writer { return o.writer }

func turnRequest() *transport.Request {
	return &transport.Request{Model: transport.Model{ID: "m"}}
}

func TestShouldStampAgentAndSequenceOnPublishedEventsWhenTurnRuns(t *testing.T) {
	script := &streamScript{events: [][]transport.Event{{
		{Type: events.EventTextDelta, Delta: "hello"},
		doneMessage(&transport.AssistantMessage{Text: "hello", StopReason: transport.StopReasonStop}),
	}}}
	var got []payload.TurnEvent
	turn := Turn{AgentID: "agent-1", Request: turnRequest(), Stream: script.stream, Emit: func(ev payload.TurnEvent) { got = append(got, ev) }}

	if _, err := RunTurn(context.Background(), turn, nil); err != nil {
		t.Fatalf("RunTurn() error = %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("published events = %d (%+v), want 3", len(got), got)
	}
	for i, ev := range got {
		if ev.Agent != "agent-1" {
			t.Errorf("event %d Agent = %q, want agent-1", i, ev.Agent)
		}
		if ev.Seq != uint64(i+1) {
			t.Errorf("event %d Seq = %d, want %d", i, ev.Seq, i+1)
		}
	}
	if got[0].Type != events.EventTextDelta || got[0].Text != "hello" {
		t.Errorf("event 0 = %+v, want text delta hello", got[0])
	}
	if got[1].Type != events.EventDone || got[1].Message != "hello" {
		t.Errorf("event 1 = %+v, want done hello", got[1])
	}
	if got[2].Type != events.EventTurnEnd || got[2].Error != "" {
		t.Errorf("event 2 = %+v, want turn end without error", got[2])
	}
}

func TestShouldContinueSequenceWhenTurnGivenSeq(t *testing.T) {
	seq := &Seq{}
	seq.Next()
	script := &streamScript{events: [][]transport.Event{{
		doneMessage(&transport.AssistantMessage{Text: "hello", StopReason: transport.StopReasonStop}),
	}}}
	var got []payload.TurnEvent
	turn := Turn{Request: turnRequest(), Stream: script.stream, Seq: seq, Emit: func(ev payload.TurnEvent) { got = append(got, ev) }}

	if _, err := RunTurn(context.Background(), turn, nil); err != nil {
		t.Fatalf("RunTurn() error = %v", err)
	}
	if len(got) == 0 || got[0].Seq != 2 {
		t.Fatalf("first Seq = %+v, want 2", got)
	}
}

func TestShouldPublishReasoningEventWithoutTextWhenReasoningDeltaArrives(t *testing.T) {
	script := &streamScript{events: [][]transport.Event{
		{
			{Type: events.EventReasoningDelta, Delta: "think"},
			{Type: events.EventTextDelta, Delta: "hello"},
			doneMessage(&transport.AssistantMessage{Text: "hello", StopReason: transport.StopReasonStop}),
		},
	}}
	var got []payload.TurnEvent
	turn := Turn{Request: turnRequest(), Stream: script.stream, Emit: func(ev payload.TurnEvent) { got = append(got, ev) }}

	if _, err := RunTurn(context.Background(), turn, nil); err != nil {
		t.Fatalf("RunTurn() error = %v", err)
	}
	if got[0].Type != events.EventReasoningDelta || got[0].Text != "" {
		t.Fatalf("event 0 = %+v, want reasoning delta without text", got[0])
	}
}

func TestShouldSkipEmptyReasoningDeltaWhenDeltaEmpty(t *testing.T) {
	script := &streamScript{events: [][]transport.Event{{
		{Type: events.EventReasoningDelta, Delta: ""},
		doneMessage(&transport.AssistantMessage{StopReason: transport.StopReasonStop}),
	}}}
	var got []payload.TurnEvent
	turn := Turn{Request: turnRequest(), Stream: script.stream, Emit: func(ev payload.TurnEvent) { got = append(got, ev) }}

	if _, err := RunTurn(context.Background(), turn, nil); err != nil {
		t.Fatalf("RunTurn() error = %v", err)
	}
	for _, ev := range got {
		if ev.Type == events.EventReasoningDelta {
			t.Fatalf("published %+v, want no reasoning event for empty delta", ev)
		}
	}
}

func TestShouldPublishTextAndNewlineOnceWhenTextDeltaThenDone(t *testing.T) {
	script := &streamScript{events: [][]transport.Event{{
		{Type: events.EventTextDelta, Delta: "hi"},
		doneMessage(&transport.AssistantMessage{Text: "hi", StopReason: transport.StopReasonStop}),
	}}}
	out := &recordingOutput{}
	turn := Turn{Request: turnRequest(), Stream: script.stream}

	if _, err := RunTurn(context.Background(), turn, out); err != nil {
		t.Fatalf("RunTurn() error = %v", err)
	}
	if strings.Join(out.text, "") != "hi" {
		t.Fatalf("text = %q, want hi", strings.Join(out.text, ""))
	}
	if len(out.lines) != 1 || out.lines[0] != "" {
		t.Fatalf("lines = %#v, want one newline", out.lines)
	}
}

func TestShouldNotWriteNewlineWhenNoTextPrinted(t *testing.T) {
	script := &streamScript{events: [][]transport.Event{{
		doneMessage(&transport.AssistantMessage{StopReason: transport.StopReasonStop}),
	}}}
	out := &recordingOutput{}
	turn := Turn{Request: turnRequest(), Stream: script.stream}

	if _, err := RunTurn(context.Background(), turn, out); err != nil {
		t.Fatalf("RunTurn() error = %v", err)
	}
	if len(out.lines) != 0 {
		t.Fatalf("lines = %#v, want none", out.lines)
	}
}

func TestShouldPublishToolEventsAndLinesWhenToolRuns(t *testing.T) {
	call := transport.ToolCall{ID: "c1", Name: "calc", Arguments: json.RawMessage("{}")}
	tool := &fakeTool{definition: transport.Tool{Name: "calc"}, results: []string{"42"}}
	script := &streamScript{events: [][]transport.Event{
		{doneMessage(&transport.AssistantMessage{StopReason: transport.StopReasonToolUse, ToolCalls: []transport.ToolCall{call}})},
		{doneMessage(&transport.AssistantMessage{Text: "done", StopReason: transport.StopReasonStop})},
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
	if len(got) != 5 {
		t.Fatalf("published events = %d (%+v), want 5", len(got), got)
	}
	if got[1].Type != events.EventToolCallStart || got[1].Name != "calc" {
		t.Fatalf("event 1 = %+v, want tool call start calc", got[1])
	}
	if got[2].Type != events.EventToolCallEnd || got[2].Result != "42" {
		t.Fatalf("event 2 = %+v, want tool call end 42", got[2])
	}
	if len(out.lines) != 2 || out.lines[0] != "start:calc {}" || out.lines[1] != "end:calc 42 " {
		t.Fatalf("lines = %#v, want start/end for calc", out.lines)
	}
}

func TestShouldPublishTurnEndWithErrorWhenStreamFails(t *testing.T) {
	script := &streamScript{err: errors.New("boom")}
	var got []payload.TurnEvent
	turn := Turn{Request: turnRequest(), Stream: script.stream, Emit: func(ev payload.TurnEvent) { got = append(got, ev) }}

	if _, err := RunTurn(context.Background(), turn, nil); err == nil {
		t.Fatal("RunTurn() error = nil, want boom")
	}
	last := got[len(got)-1]
	if last.Type != events.EventTurnEnd || last.Error != "boom" {
		t.Fatalf("last event = %+v, want turn end boom", last)
	}
}

func TestShouldPublishTurnCanceledWhenAgentCanceled(t *testing.T) {
	var got []payload.TurnEvent
	var built *Agent
	turn := Turn{
		Request: turnRequest(),
		Stream: func(ctx context.Context, req *transport.Request) (transport.Stream, error) {
			built.Cancel()
			return nil, errors.New("stop")
		},
		Hooks: Hooks{OnAgent: func(a *Agent) { built = a }},
		Emit:  func(ev payload.TurnEvent) { got = append(got, ev) },
	}

	if _, err := RunTurn(context.Background(), turn, nil); !errors.Is(err, ErrCanceled) {
		t.Fatalf("RunTurn() error = %v, want ErrCanceled", err)
	}
	last := got[len(got)-1]
	if last.Type != events.EventTurnCanceled || last.Error != "canceled" {
		t.Fatalf("last event = %+v, want turn canceled", last)
	}
}

func TestShouldAppendNewlineWhenPrintedTextThenStreamFails(t *testing.T) {
	script := &streamScript{events: [][]transport.Event{{
		{Type: events.EventTextDelta, Delta: "hi"},
		{Type: events.EventError, Error: "boom"},
	}}}
	out := &recordingOutput{}
	turn := Turn{Request: turnRequest(), Stream: script.stream}

	if _, err := RunTurn(context.Background(), turn, out); err == nil {
		t.Fatal("RunTurn() error = nil, want boom")
	}
	if len(out.lines) != 1 {
		t.Fatalf("lines = %#v, want one newline after printed text", out.lines)
	}
}

func TestShouldApplyCostAndReportUsageToHookWhenStepHasUsage(t *testing.T) {
	script := &streamScript{events: [][]transport.Event{{
		doneMessage(&transport.AssistantMessage{
			Text:       "hello",
			StopReason: transport.StopReasonStop,
			Usage:      transport.Usage{Input: 10, Output: 5},
		}),
	}}}
	cost := &transport.Cost{Total: 1.5}
	var gotUsage *transport.Usage
	var gotWindow int
	turn := Turn{
		Request:       turnRequest(),
		Stream:        script.stream,
		ContextWindow: 200000,
		Cost:          func(*transport.Usage) *transport.Cost { return cost },
		Hooks: Hooks{OnUsage: func(u *transport.Usage, window int) {
			gotUsage = u
			gotWindow = window
		}},
	}

	if _, err := RunTurn(context.Background(), turn, nil); err != nil {
		t.Fatalf("RunTurn() error = %v", err)
	}
	if gotUsage == nil || gotUsage.Cost != cost {
		t.Fatalf("usage = %+v, want cost pointer applied", gotUsage)
	}
	if gotWindow != 200000 {
		t.Fatalf("context window = %d, want 200000", gotWindow)
	}
}

func TestShouldReturnBorrowErrorBeforeRunningWhenBorrowFails(t *testing.T) {
	borrowErr := errors.New("no slot")
	script := &streamScript{events: [][]transport.Event{{
		doneMessage(&transport.AssistantMessage{StopReason: transport.StopReasonStop}),
	}}}
	var got []payload.TurnEvent
	turn := Turn{
		Request: turnRequest(),
		Stream:  script.stream,
		Borrow:  func(context.Context, io.Writer) (Tool, func(), error) { return nil, nil, borrowErr },
		Emit:    func(ev payload.TurnEvent) { got = append(got, ev) },
	}

	if _, err := RunTurn(context.Background(), turn, nil); !errors.Is(err, borrowErr) {
		t.Fatalf("RunTurn() error = %v, want no slot", err)
	}
	if len(script.requests) != 0 {
		t.Errorf("provider requests = %d, want 0", len(script.requests))
	}
	if len(got) != 0 {
		t.Errorf("published events = %+v, want none", got)
	}
}

func TestShouldReleaseBorrowedToolWhenTurnFails(t *testing.T) {
	script := &streamScript{err: errors.New("boom")}
	released := 0
	turn := Turn{
		Request: turnRequest(),
		Stream:  script.stream,
		Borrow:  func(context.Context, io.Writer) (Tool, func(), error) { return &fakeTool{}, func() { released++ }, nil },
	}

	if _, err := RunTurn(context.Background(), turn, nil); err == nil {
		t.Fatal("RunTurn() error = nil, want boom")
	}
	if released != 1 {
		t.Fatalf("released = %d, want 1", released)
	}
}

func TestShouldAppendUserAndStepsToStoreWhenStoreSet(t *testing.T) {
	store, err := sessions.CreateStore(t.TempDir(), "/work/proj", sessions.StoreOptions{})
	if err != nil {
		t.Fatalf("CreateStore error: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	script := &streamScript{events: [][]transport.Event{{
		doneMessage(&transport.AssistantMessage{Text: "hello", StopReason: transport.StopReasonStop}),
	}}}
	turn := Turn{Request: turnRequest(), Stream: script.stream, Store: store, UserText: "hi"}

	if _, err := RunTurn(context.Background(), turn, nil); err != nil {
		t.Fatalf("RunTurn() error = %v", err)
	}
	entries := store.Entries()
	if len(entries) != 2 {
		t.Fatalf("entries = %d (%+v), want 2", len(entries), entries)
	}
	if entries[0].Message == nil || entries[0].Message.Role != transport.RoleUser || entries[0].Message.Text != "hi" {
		t.Errorf("entry 0 = %+v, want user hi", entries[0])
	}
	if entries[1].Message == nil || entries[1].Message.Role != transport.RoleAssistant || entries[1].Message.Text != "hello" {
		t.Errorf("entry 1 = %+v, want assistant hello", entries[1])
	}
}

func TestShouldReturnStepErrorAndPublishTurnEndWhenOnStepFails(t *testing.T) {
	stopErr := errors.New("stop")
	script := &streamScript{events: [][]transport.Event{{
		doneMessage(&transport.AssistantMessage{Text: "hello", StopReason: transport.StopReasonStop}),
	}}}
	var got []payload.TurnEvent
	turn := Turn{
		Request: turnRequest(),
		Stream:  script.stream,
		OnStep:  func(Step) error { return stopErr },
		Emit:    func(ev payload.TurnEvent) { got = append(got, ev) },
	}

	if _, err := RunTurn(context.Background(), turn, nil); !errors.Is(err, stopErr) {
		t.Fatalf("RunTurn() error = %v, want stop", err)
	}
	last := got[len(got)-1]
	if last.Type != events.EventTurnEnd || last.Error != "stop" {
		t.Fatalf("last event = %+v, want turn end stop", last)
	}
}

func TestShouldUseDiscardOutputWhenOutputNil(t *testing.T) {
	script := &streamScript{events: [][]transport.Event{{
		{Type: events.EventTextDelta, Delta: "hello"},
		doneMessage(&transport.AssistantMessage{Text: "hello", StopReason: transport.StopReasonStop}),
	}}}
	turn := Turn{Request: turnRequest(), Stream: script.stream}

	if _, err := RunTurn(context.Background(), turn, nil); err != nil {
		t.Fatalf("RunTurn() error = %v, want nil with default discard output", err)
	}
}

func TestShouldWriteLineFormatWhenLineOutputMethodsCalled(t *testing.T) {
	var term recordingTerm
	out := NewLineOutput(&term, io.Discard)
	if err := out.Text("hi"); err != nil {
		t.Fatalf("Text error = %v", err)
	}
	if err := out.Newline(); err != nil {
		t.Fatalf("Newline error = %v", err)
	}
	if err := out.ToolStart("codemode", "{\"code\":1}"); err != nil {
		t.Fatalf("ToolStart error = %v", err)
	}
	if err := out.ToolStart("codemode", ""); err != nil {
		t.Fatalf("ToolStart empty error = %v", err)
	}
	if err := out.ToolEnd("codemode", "2", ""); err != nil {
		t.Fatalf("ToolEnd error = %v", err)
	}
	if err := out.ToolEnd("codemode", "", "boom"); err != nil {
		t.Fatalf("ToolEnd err error = %v", err)
	}
	if err := out.ToolCancel("codemode"); err != nil {
		t.Fatalf("ToolCancel error = %v", err)
	}
	want := "write:hi|line:|line:tool_call_start: codemode {\"code\":1}|line:tool_call_start: codemode|line:tool_call_end: codemode 2|line:tool_call_end: codemode error: boom|line:tool_call_canceled: codemode|"
	if got := term.String(); got != want {
		t.Fatalf("term = %q, want %q", got, want)
	}
}

type recordingTerm struct {
	parts []string
}

func (r *recordingTerm) Write(text string) error {
	r.parts = append(r.parts, "write:"+text)
	return nil
}

func (r *recordingTerm) WriteLine(text string) error {
	r.parts = append(r.parts, "line:"+text)
	return nil
}

func (r *recordingTerm) String() string { return strings.Join(r.parts, "|") + "|" }
