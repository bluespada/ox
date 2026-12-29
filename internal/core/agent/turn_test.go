package agent

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/bluespada/ox/internal/core/sessions"
	"github.com/bluespada/ox/internal/protocol"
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

func turnRequest() *protocol.Request {
	return &protocol.Request{Model: protocol.Model{ID: "m"}}
}

func TestShouldStampAgentAndSequenceOnPublishedEventsWhenTurnRuns(t *testing.T) {
	script := &streamScript{events: [][]protocol.Event{{
		{Type: protocol.EventTextDelta, Delta: "hello"},
		doneMessage(&protocol.AssistantMessage{Text: "hello", StopReason: protocol.StopReasonStop}),
	}}}
	var got []protocol.TurnEvent
	turn := Turn{SessionID: "session-1", Request: turnRequest(), Stream: script.stream, Emit: func(ev protocol.TurnEvent) { got = append(got, ev) }}

	if _, err := RunTurn(context.Background(), &turn, nil); err != nil {
		t.Fatalf("RunTurn() error = %v", err)
	}
	if len(got) != 4 {
		t.Fatalf("published events = %d (%+v), want 4", len(got), got)
	}
	for i, ev := range got {
		if ev.Session != "session-1" {
			t.Errorf("event %d Session = %q, want session-1", i, ev.Session)
		}
		if ev.Seq != uint64(i+1) {
			t.Errorf("event %d Seq = %d, want %d", i, ev.Seq, i+1)
		}
	}
	if got[0].Topic != protocol.EventTextDelta || got[0].Text != "hello" {
		t.Errorf("event 0 = %+v, want text delta hello", got[0])
	}
	if got[1].Topic != protocol.TopicUsage || got[1].UsageState == nil || got[1].UsageState.Turn.Output != 2 {
		t.Errorf("event 1 = %+v, want live usage estimate of 2 output tokens", got[1])
	}
	if got[2].Topic != protocol.EventDone || got[2].Message != "hello" {
		t.Errorf("event 2 = %+v, want done hello", got[2])
	}
	if got[3].Topic != protocol.TopicTurnEnd || got[3].Error != "" {
		t.Errorf("event 3 = %+v, want turn end without error", got[3])
	}
}

func TestShouldContinueSequenceWhenTurnGivenSeq(t *testing.T) {
	seq := &Seq{}
	seq.Next()
	script := &streamScript{events: [][]protocol.Event{{
		doneMessage(&protocol.AssistantMessage{Text: "hello", StopReason: protocol.StopReasonStop}),
	}}}
	var got []protocol.TurnEvent
	turn := Turn{Request: turnRequest(), Stream: script.stream, Seq: seq, Emit: func(ev protocol.TurnEvent) { got = append(got, ev) }}

	if _, err := RunTurn(context.Background(), &turn, nil); err != nil {
		t.Fatalf("RunTurn() error = %v", err)
	}
	if len(got) == 0 || got[0].Seq != 2 {
		t.Fatalf("first Seq = %+v, want 2", got)
	}
}

func TestShouldPublishReasoningEventWithTextWhenReasoningDeltaArrives(t *testing.T) {
	script := &streamScript{events: [][]protocol.Event{
		{
			{Type: protocol.EventReasoningDelta, Delta: "think"},
			{Type: protocol.EventTextDelta, Delta: "hello"},
			doneMessage(&protocol.AssistantMessage{Text: "hello", StopReason: protocol.StopReasonStop}),
		},
	}}
	var got []protocol.TurnEvent
	turn := Turn{Request: turnRequest(), Stream: script.stream, Emit: func(ev protocol.TurnEvent) { got = append(got, ev) }}

	if _, err := RunTurn(context.Background(), &turn, nil); err != nil {
		t.Fatalf("RunTurn() error = %v", err)
	}
	if got[0].Topic != protocol.EventReasoningDelta || got[0].Text != "think" {
		t.Fatalf("event 0 = %+v, want reasoning delta think", got[0])
	}
}

func TestShouldSkipEmptyReasoningDeltaWhenDeltaEmpty(t *testing.T) {
	script := &streamScript{events: [][]protocol.Event{{
		{Type: protocol.EventReasoningDelta, Delta: ""},
		doneMessage(&protocol.AssistantMessage{StopReason: protocol.StopReasonStop}),
	}}}
	var got []protocol.TurnEvent
	turn := Turn{Request: turnRequest(), Stream: script.stream, Emit: func(ev protocol.TurnEvent) { got = append(got, ev) }}

	if _, err := RunTurn(context.Background(), &turn, nil); err != nil {
		t.Fatalf("RunTurn() error = %v", err)
	}
	for _, ev := range got {
		if ev.Topic == protocol.EventReasoningDelta {
			t.Fatalf("published %+v, want no reasoning event for empty delta", ev)
		}
	}
}

func TestShouldPublishTextAndNewlineOnceWhenTextDeltaThenDone(t *testing.T) {
	script := &streamScript{events: [][]protocol.Event{{
		{Type: protocol.EventTextDelta, Delta: "hi"},
		doneMessage(&protocol.AssistantMessage{Text: "hi", StopReason: protocol.StopReasonStop}),
	}}}
	out := &recordingOutput{}
	turn := Turn{Request: turnRequest(), Stream: script.stream}

	if _, err := RunTurn(context.Background(), &turn, out); err != nil {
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
	script := &streamScript{events: [][]protocol.Event{{
		doneMessage(&protocol.AssistantMessage{StopReason: protocol.StopReasonStop}),
	}}}
	out := &recordingOutput{}
	turn := Turn{Request: turnRequest(), Stream: script.stream}

	if _, err := RunTurn(context.Background(), &turn, out); err != nil {
		t.Fatalf("RunTurn() error = %v", err)
	}
	if len(out.lines) != 0 {
		t.Fatalf("lines = %#v, want none", out.lines)
	}
}

func TestShouldPublishToolEventsAndLinesWhenToolRuns(t *testing.T) {
	call := protocol.ToolCall{ID: "c1", Name: "calc", Arguments: json.RawMessage("{}")}
	tool := &fakeTool{definition: protocol.ToolDefinition{Name: "calc"}, results: []string{"42"}}
	script := &streamScript{events: [][]protocol.Event{
		{doneMessage(&protocol.AssistantMessage{StopReason: protocol.StopReasonToolUse, ToolCalls: []protocol.ToolCall{call}})},
		{doneMessage(&protocol.AssistantMessage{Text: "done", StopReason: protocol.StopReasonStop})},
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
	if len(got) != 5 {
		t.Fatalf("published events = %d (%+v), want 5", len(got), got)
	}
	if got[1].Topic != protocol.EventToolCallStart || got[1].Name != "calc" {
		t.Fatalf("event 1 = %+v, want tool call start calc", got[1])
	}
	if got[2].Topic != protocol.EventToolCallEnd || got[2].Result != "42" {
		t.Fatalf("event 2 = %+v, want tool call end 42", got[2])
	}
	if len(out.lines) != 2 || out.lines[0] != "start:calc {}" || out.lines[1] != "end:calc 42 " {
		t.Fatalf("lines = %#v, want start/end for calc", out.lines)
	}
}

func TestShouldPublishTurnEndWithErrorWhenStreamFails(t *testing.T) {
	script := &streamScript{err: errors.New("boom")}
	var got []protocol.TurnEvent
	turn := Turn{Request: turnRequest(), Stream: script.stream, Emit: func(ev protocol.TurnEvent) { got = append(got, ev) }}

	if _, err := RunTurn(context.Background(), &turn, nil); err == nil {
		t.Fatal("RunTurn() error = nil, want boom")
	}
	last := got[len(got)-1]
	if last.Topic != protocol.TopicTurnEnd || last.Error != "boom" {
		t.Fatalf("last event = %+v, want turn end boom", last)
	}
}

func TestShouldPublishTurnCanceledWhenAgentCanceled(t *testing.T) {
	var got []protocol.TurnEvent
	var built *Agent
	turn := Turn{
		Request: turnRequest(),
		Stream: func(ctx context.Context, req *protocol.Request) (protocol.Stream, error) {
			built.Cancel()
			return nil, errors.New("stop")
		},
		Hooks: Hooks{OnAgent: func(a *Agent) { built = a }},
		Emit:  func(ev protocol.TurnEvent) { got = append(got, ev) },
	}

	if _, err := RunTurn(context.Background(), &turn, nil); !errors.Is(err, ErrCanceled) {
		t.Fatalf("RunTurn() error = %v, want ErrCanceled", err)
	}
	last := got[len(got)-1]
	if last.Topic != protocol.TopicTurnCanceled || last.Error != "canceled" {
		t.Fatalf("last event = %+v, want turn canceled", last)
	}
}

func TestShouldAppendNewlineWhenPrintedTextThenStreamFails(t *testing.T) {
	script := &streamScript{events: [][]protocol.Event{{
		{Type: protocol.EventTextDelta, Delta: "hi"},
		{Type: protocol.EventError, Error: "boom"},
	}}}
	out := &recordingOutput{}
	turn := Turn{Request: turnRequest(), Stream: script.stream}

	if _, err := RunTurn(context.Background(), &turn, out); err == nil {
		t.Fatal("RunTurn() error = nil, want boom")
	}
	if len(out.lines) != 1 {
		t.Fatalf("lines = %#v, want one newline after printed text", out.lines)
	}
}

func TestShouldApplyCostAndReportUsageToHookWhenStepHasUsage(t *testing.T) {
	script := &streamScript{events: [][]protocol.Event{{
		doneMessage(&protocol.AssistantMessage{
			Text:       "hello",
			StopReason: protocol.StopReasonStop,
			Usage:      protocol.Usage{Input: 10, Output: 5},
		}),
	}}}
	cost := &protocol.Cost{Total: 1.5}
	var gotUsage *protocol.Usage
	var gotWindow int
	turn := Turn{
		Request:       turnRequest(),
		Stream:        script.stream,
		ContextWindow: 200000,
		Cost:          func(*protocol.Usage) *protocol.Cost { return cost },
		Hooks: Hooks{OnUsage: func(u *protocol.Usage, window int) {
			gotUsage = u
			gotWindow = window
		}},
	}

	if _, err := RunTurn(context.Background(), &turn, nil); err != nil {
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
	script := &streamScript{events: [][]protocol.Event{{
		doneMessage(&protocol.AssistantMessage{StopReason: protocol.StopReasonStop}),
	}}}
	var got []protocol.TurnEvent
	turn := Turn{
		Request: turnRequest(),
		Stream:  script.stream,
		Borrow:  func(context.Context, io.Writer) (ModelTool, func(), error) { return nil, nil, borrowErr },
		Emit:    func(ev protocol.TurnEvent) { got = append(got, ev) },
	}

	if _, err := RunTurn(context.Background(), &turn, nil); !errors.Is(err, borrowErr) {
		t.Fatalf("RunTurn() error = %v, want no slot", err)
	}
	if len(script.requests) != 0 {
		t.Errorf("provider requests = %d, want 0", len(script.requests))
	}
	if len(got) != 1 || got[0].Topic != protocol.TopicTurnEnd || got[0].Error != borrowErr.Error() {
		t.Errorf("published events = %+v, want one turn end carrying the borrow error", got)
	}
}

func TestShouldReleaseBorrowedToolWhenTurnFails(t *testing.T) {
	script := &streamScript{err: errors.New("boom")}
	released := 0
	turn := Turn{
		Request: turnRequest(),
		Stream:  script.stream,
		Borrow: func(context.Context, io.Writer) (ModelTool, func(), error) {
			return &fakeTool{}, func() { released++ }, nil
		},
	}

	if _, err := RunTurn(context.Background(), &turn, nil); err == nil {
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
	script := &streamScript{events: [][]protocol.Event{{
		doneMessage(&protocol.AssistantMessage{Text: "hello", StopReason: protocol.StopReasonStop}),
	}}}
	turn := Turn{Request: turnRequest(), Stream: script.stream, Store: store, UserText: "hi"}

	if _, err := RunTurn(context.Background(), &turn, nil); err != nil {
		t.Fatalf("RunTurn() error = %v", err)
	}
	entries := store.Entries()
	if len(entries) != 2 {
		t.Fatalf("entries = %d (%+v), want 2", len(entries), entries)
	}
	if entries[0].Message == nil || entries[0].Message.Role != protocol.RoleUser || entries[0].Message.Text != "hi" {
		t.Errorf("entry 0 = %+v, want user hi", entries[0])
	}
	if entries[1].Message == nil || entries[1].Message.Role != protocol.RoleAssistant || entries[1].Message.Text != "hello" {
		t.Errorf("entry 1 = %+v, want assistant hello", entries[1])
	}
}

func TestShouldReturnStepErrorAndPublishTurnEndWhenOnStepFails(t *testing.T) {
	stopErr := errors.New("stop")
	script := &streamScript{events: [][]protocol.Event{{
		doneMessage(&protocol.AssistantMessage{Text: "hello", StopReason: protocol.StopReasonStop}),
	}}}
	var got []protocol.TurnEvent
	turn := Turn{
		Request: turnRequest(),
		Stream:  script.stream,
		OnStep:  func(Step) error { return stopErr },
		Emit:    func(ev protocol.TurnEvent) { got = append(got, ev) },
	}

	if _, err := RunTurn(context.Background(), &turn, nil); !errors.Is(err, stopErr) {
		t.Fatalf("RunTurn() error = %v, want stop", err)
	}
	last := got[len(got)-1]
	if last.Topic != protocol.TopicTurnEnd || last.Error != "stop" {
		t.Fatalf("last event = %+v, want turn end stop", last)
	}
}

func TestShouldUseDiscardOutputWhenOutputNil(t *testing.T) {
	script := &streamScript{events: [][]protocol.Event{{
		{Type: protocol.EventTextDelta, Delta: "hello"},
		doneMessage(&protocol.AssistantMessage{Text: "hello", StopReason: protocol.StopReasonStop}),
	}}}
	turn := Turn{Request: turnRequest(), Stream: script.stream}

	if _, err := RunTurn(context.Background(), &turn, nil); err != nil {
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

func TestShouldAccumulateLiveUsageIntoTheTurnTotal(t *testing.T) {
	call := protocol.ToolCall{ID: "c1", Name: "calc", Arguments: json.RawMessage("{}")}
	tool := &fakeTool{definition: protocol.ToolDefinition{Name: "calc"}, results: []string{"42"}}
	script := &streamScript{events: [][]protocol.Event{
		{
			{Type: protocol.EventUsage, Usage: &protocol.Usage{Input: 10, Output: 2}},
			doneMessage(&protocol.AssistantMessage{
				StopReason: protocol.StopReasonToolUse,
				ToolCalls:  []protocol.ToolCall{call},
				Usage:      protocol.Usage{Input: 10, Output: 5},
			}),
		},
		{
			{Type: protocol.EventUsage, Usage: &protocol.Usage{Input: 12, Output: 1}},
			doneMessage(&protocol.AssistantMessage{
				Text:       "done",
				StopReason: protocol.StopReasonStop,
				Usage:      protocol.Usage{Input: 12, Output: 3},
			}),
		},
	}}
	var got []protocol.TurnEvent
	turn := Turn{
		Request: turnRequest(),
		Stream:  script.stream,
		Borrow:  func(context.Context, io.Writer) (ModelTool, func(), error) { return tool, func() {}, nil },
		Emit:    func(ev protocol.TurnEvent) { got = append(got, ev) },
	}

	if _, err := RunTurn(context.Background(), &turn, nil); err != nil {
		t.Fatalf("RunTurn() error = %v", err)
	}
	var totals [][2]int
	for _, ev := range got {
		if ev.Topic == protocol.TopicUsage && ev.UsageState != nil {
			totals = append(totals, [2]int{ev.UsageState.Turn.Input, ev.UsageState.Turn.Output})
		}
	}
	want := [][2]int{{10, 2}, {10, 5}, {22, 6}, {22, 8}}
	if len(totals) != len(want) {
		t.Fatalf("turn usage totals = %v, want %v", totals, want)
	}
	for i := range want {
		if totals[i] != want[i] {
			t.Fatalf("turn usage totals = %v, want %v", totals, want)
		}
	}
}

func TestShouldPublishStepAndTurnUsageWithDuration(t *testing.T) {
	script := &streamScript{events: [][]protocol.Event{{
		doneMessage(&protocol.AssistantMessage{
			Text:       "hi",
			StopReason: protocol.StopReasonStop,
			Usage:      protocol.Usage{Input: 10, Output: 5, TotalTokens: 15},
		}),
	}}}
	var got []protocol.TurnEvent
	turn := Turn{SessionID: "session-1", Request: turnRequest(), Stream: script.stream, Emit: func(ev protocol.TurnEvent) { got = append(got, ev) }}
	if _, err := RunTurn(context.Background(), &turn, nil); err != nil {
		t.Fatalf("RunTurn() error = %v", err)
	}
	var usage *protocol.TurnEvent
	for i := range got {
		if got[i].Topic == protocol.TopicUsage {
			usage = &got[i]
		}
	}
	if usage == nil {
		t.Fatalf("no usage event in %+v", got)
	}
	if usage.UsageState == nil || usage.UsageState.Turn.Input != 10 || usage.UsageState.Turn.Output != 5 {
		t.Errorf("usage = %+v, want total 10/5", usage.UsageState)
	}
	last := got[len(got)-1]
	if last.Topic != protocol.TopicTurnEnd || last.DurationMs < 0 {
		t.Errorf("last event = %+v, want turn end with duration", last)
	}
}

func TestShouldPublishIdleSnapshotAfterTurnCommits(t *testing.T) {
	root := t.TempDir()
	store, err := sessions.CreateStore(root, "/work/proj", sessions.StoreOptions{})
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	defer func() { _ = store.Close() }()
	script := &streamScript{events: [][]protocol.Event{{
		doneMessage(&protocol.AssistantMessage{
			Text: "done", StopReason: protocol.StopReasonStop,
			Usage: protocol.Usage{Input: 40, Output: 6, TotalTokens: 46},
		}),
	}}}
	var got []protocol.TurnEvent
	turn := Turn{
		Request: turnRequest(), Stream: script.stream, Store: store, UserText: "hi",
		SessionUsage: protocol.Usage{Input: 100, Output: 10, TotalTokens: 110},
		SessionTurns: 2, SessionCWD: "/work/proj",
		Emit: func(ev protocol.TurnEvent) { got = append(got, ev) },
	}
	if _, err := RunTurn(context.Background(), &turn, nil); err != nil {
		t.Fatalf("RunTurn() error = %v", err)
	}
	var last *protocol.UsageState
	for i := range got {
		if got[i].Topic == protocol.TopicUsage && got[i].UsageState != nil {
			last = got[i].UsageState
		}
	}
	if last == nil {
		t.Fatal("no usage event published")
	}
	if last.Turns != 3 {
		t.Fatalf("committed Turns = %d, want 3", last.Turns)
	}
	if last.Turn != (protocol.Usage{}) {
		t.Fatalf("committed Turn = %+v, want zeroed", last.Turn)
	}
	if last.Session.Input != 140 || last.Session.Output != 16 {
		t.Fatalf("committed Session = %+v, want 140/16 including the turn", last.Session)
	}
	if last.ContextUsed != 40 {
		t.Fatalf("committed ContextUsed = %d, want 40", last.ContextUsed)
	}
}

func TestShouldReportNewestResponseContextAcrossSteps(t *testing.T) {
	tool := &fakeTool{definition: protocol.ToolDefinition{Name: "calc"}, results: []string{"42"}}
	call := protocol.ToolCall{ID: "c1", Name: "calc", Arguments: json.RawMessage("{}")}
	script := &streamScript{events: [][]protocol.Event{
		{
			doneMessage(&protocol.AssistantMessage{
				StopReason: protocol.StopReasonToolUse, ToolCalls: []protocol.ToolCall{call},
				Usage: protocol.Usage{Input: 100, Output: 5, CacheRead: 20},
			}),
		},
		{
			doneMessage(&protocol.AssistantMessage{
				Text: "done", StopReason: protocol.StopReasonStop,
				Usage: protocol.Usage{Input: 130, Output: 3, CacheRead: 10},
			}),
		},
	}}
	var got []protocol.TurnEvent
	turn := Turn{
		Request: turnRequest(), Stream: script.stream, ContextWindow: 1000,
		Borrow: func(context.Context, io.Writer) (ModelTool, func(), error) { return tool, func() {}, nil },
		Emit:   func(ev protocol.TurnEvent) { got = append(got, ev) },
	}
	if _, err := RunTurn(context.Background(), &turn, nil); err != nil {
		t.Fatalf("RunTurn() error = %v", err)
	}
	var contexts []int
	for _, ev := range got {
		if ev.Topic == protocol.TopicUsage && ev.UsageState != nil {
			contexts = append(contexts, ev.UsageState.ContextUsed)
		}
	}
	if contexts[len(contexts)-1] != 140 {
		t.Fatalf("final ContextUsed = %d, want 140 (newest input 130 + cache read 10, not the summed turn)", contexts[len(contexts)-1])
	}
}
func TestShouldPublishLiveOutputEstimateAsTextDeltasStream(t *testing.T) {
	script := &streamScript{events: [][]protocol.Event{{
		{Type: protocol.EventTextDelta, Delta: "abcd"},
		{Type: protocol.EventTextDelta, Delta: "efgh"},
		doneMessage(&protocol.AssistantMessage{Text: "abcdefgh", StopReason: protocol.StopReasonStop}),
	}}}
	var got []protocol.TurnEvent
	turn := Turn{Request: turnRequest(), Stream: script.stream, Emit: func(ev protocol.TurnEvent) { got = append(got, ev) }}
	if _, err := RunTurn(context.Background(), &turn, nil); err != nil {
		t.Fatalf("RunTurn() error = %v", err)
	}
	var estimates []int
	for _, ev := range got {
		if ev.Topic == protocol.TopicUsage && ev.UsageState != nil {
			estimates = append(estimates, ev.UsageState.Turn.Output)
		}
	}
	if len(estimates) != 2 || estimates[0] != 1 || estimates[1] != 2 {
		t.Fatalf("live output estimates = %v, want [1 2]", estimates)
	}
}

func TestShouldReplaceDeltaEstimateWithProviderSnapshot(t *testing.T) {
	script := &streamScript{events: [][]protocol.Event{{
		{Type: protocol.EventTextDelta, Delta: "abcdefgh"},
		{Type: protocol.EventUsage, Usage: &protocol.Usage{Input: 50, Output: 3}},
		doneMessage(&protocol.AssistantMessage{
			Text: "abcdefgh", StopReason: protocol.StopReasonStop,
			Usage: protocol.Usage{Input: 50, Output: 3},
		}),
	}}}
	var got []protocol.TurnEvent
	turn := Turn{Request: turnRequest(), Stream: script.stream, Emit: func(ev protocol.TurnEvent) { got = append(got, ev) }}
	if _, err := RunTurn(context.Background(), &turn, nil); err != nil {
		t.Fatalf("RunTurn() error = %v", err)
	}
	var lastEstimate, lastSnapshot int
	for _, ev := range got {
		if ev.Topic != protocol.TopicUsage || ev.UsageState == nil {
			continue
		}
		if ev.UsageState.Turn.Input == 50 {
			lastSnapshot = ev.UsageState.Turn.Output
		} else {
			lastEstimate = ev.UsageState.Turn.Output
		}
	}
	if lastEstimate != 2 {
		t.Fatalf("estimate before snapshot = %d, want 2", lastEstimate)
	}
	if lastSnapshot != 3 {
		t.Fatalf("provider snapshot output = %d, want 3", lastSnapshot)
	}
}

func TestShouldResetDeltaEstimateForTheNextStep(t *testing.T) {
	tool := &fakeTool{definition: protocol.ToolDefinition{Name: "calc"}, results: []string{"42"}}
	call := protocol.ToolCall{ID: "c1", Name: "calc", Arguments: json.RawMessage("{}")}
	script := &streamScript{events: [][]protocol.Event{
		{
			{Type: protocol.EventTextDelta, Delta: "abcdefgh"},
			doneMessage(&protocol.AssistantMessage{
				StopReason: protocol.StopReasonToolUse, ToolCalls: []protocol.ToolCall{call},
				Usage: protocol.Usage{Input: 10, Output: 2},
			}),
		},
		{
			{Type: protocol.EventTextDelta, Delta: "ijkl"},
			doneMessage(&protocol.AssistantMessage{
				Text: "ijkl", StopReason: protocol.StopReasonStop, Usage: protocol.Usage{Input: 12, Output: 1},
			}),
		},
	}}
	var got []protocol.TurnEvent
	turn := Turn{
		Request: turnRequest(), Stream: script.stream,
		Borrow: func(context.Context, io.Writer) (ModelTool, func(), error) { return tool, func() {}, nil },
		Emit:   func(ev protocol.TurnEvent) { got = append(got, ev) },
	}
	if _, err := RunTurn(context.Background(), &turn, nil); err != nil {
		t.Fatalf("RunTurn() error = %v", err)
	}
	var totals [][2]int
	for _, ev := range got {
		if ev.Topic == protocol.TopicUsage && ev.UsageState != nil {
			totals = append(totals, [2]int{ev.UsageState.Turn.Input, ev.UsageState.Turn.Output})
		}
	}
	// Step one estimates 2 then commits 10/2; step two estimates 12/3 then
	// commits 22/3. The estimate starts from the committed total, not the
	// previous step's text.
	want := [][2]int{{0, 2}, {10, 2}, {10, 3}, {22, 3}}
	if len(totals) != len(want) {
		t.Fatalf("usage totals = %v, want %v", totals, want)
	}
	for i := range want {
		if totals[i] != want[i] {
			t.Fatalf("usage totals = %v, want %v", totals, want)
		}
	}
}
