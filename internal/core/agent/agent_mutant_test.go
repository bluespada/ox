package agent

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/bluespada/ox/internal/schema/events"
	"github.com/bluespada/ox/internal/schema/transport"
)

func TestShouldStopAfterResponseWhenToolUseHasNoToolCalls(t *testing.T) {
	script := &streamScript{events: [][]transport.Event{{
		doneMessage(&transport.AssistantMessage{Text: "done", StopReason: transport.StopReasonToolUse}),
	}}}
	base := &transport.Request{Messages: []transport.Message{{Role: transport.RoleUser, Text: "hi"}}}

	steps, err := New("", Options{Tools: []Tool{&fakeTool{definition: transport.Tool{Name: "codemode"}}}}).Run(context.Background(), script.stream, base, nil)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if len(script.requests) != 1 {
		t.Errorf("provider requests = %d, want 1", len(script.requests))
	}
	if len(steps) != 1 || steps[0].Message.Text != "done" {
		t.Errorf("steps = %#v, want one assistant step done", steps)
	}
}

func TestShouldRunConsecutiveToolRoundsWhenModelCallsToolsTwice(t *testing.T) {
	first := transport.ToolCall{ID: "c1", Name: "codemode", Arguments: json.RawMessage(`{"code":"1","status":"one"}`)}
	second := transport.ToolCall{ID: "c2", Name: "codemode", Arguments: json.RawMessage(`{"code":"2","status":"two"}`)}
	tool := &fakeTool{definition: transport.Tool{Name: "codemode"}, results: []string{"ok", "ok"}}
	script := &streamScript{events: [][]transport.Event{
		{doneMessage(&transport.AssistantMessage{StopReason: transport.StopReasonToolUse, ToolCalls: []transport.ToolCall{first}})},
		{doneMessage(&transport.AssistantMessage{StopReason: transport.StopReasonToolUse, ToolCalls: []transport.ToolCall{second}})},
		{doneMessage(&transport.AssistantMessage{Text: "final", StopReason: transport.StopReasonStop})},
	}}
	base := &transport.Request{Messages: []transport.Message{{Role: transport.RoleUser, Text: "hi"}}}

	steps, err := New("", Options{Tools: []Tool{tool}}).Run(context.Background(), script.stream, base, nil)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if len(script.requests) != 3 {
		t.Fatalf("provider requests = %d, want 3", len(script.requests))
	}
	if len(steps) != 5 {
		t.Fatalf("steps = %d, want 5", len(steps))
	}
	if !reflect.DeepEqual(tool.arguments, []string{`{"code":"1","status":"one"}`, `{"code":"2","status":"two"}`}) {
		t.Errorf("tool arguments = %#v, want [{\"code\":\"1\",\"status\":\"one\"} {\"code\":\"2\",\"status\":\"two\"}]", tool.arguments)
	}
	want := []transport.Message{
		{Role: transport.RoleUser, Text: "hi"},
		{Role: transport.RoleAssistant, ToolCalls: []transport.ToolCall{first}},
		{Role: transport.RoleTool, ToolCallID: "c1", ToolName: "codemode", Text: "ok"},
		{Role: transport.RoleAssistant, ToolCalls: []transport.ToolCall{second}},
		{Role: transport.RoleTool, ToolCallID: "c2", ToolName: "codemode", Text: "ok"},
	}
	got := script.requests[2].Messages
	if len(got) != len(want) {
		t.Fatalf("third request messages = %#v, want %#v", got, want)
	}
	for i := range want {
		if got[i].Role != want[i].Role || got[i].Text != want[i].Text || got[i].ToolCallID != want[i].ToolCallID {
			t.Errorf("third request message %d = %#v, want %#v", i, got[i], want[i])
		}
	}
}

func TestShouldReturnCallbackErrorBeforeRunningToolWhenStartEventFails(t *testing.T) {
	call := transport.ToolCall{ID: "c1", Name: "calc", Arguments: json.RawMessage(`{}`)}
	tool := &fakeTool{definition: transport.Tool{Name: "calc"}, results: []string{"42"}}
	script := &streamScript{events: [][]transport.Event{
		{doneMessage(&transport.AssistantMessage{StopReason: transport.StopReasonToolUse, ToolCalls: []transport.ToolCall{call}})},
		{doneMessage(&transport.AssistantMessage{Text: "done", StopReason: transport.StopReasonStop})},
	}}
	base := &transport.Request{Messages: []transport.Message{{Role: transport.RoleUser, Text: "hi"}}}
	stopErr := errors.New("stop")

	steps, err := New("", Options{Tools: []Tool{tool}}).Run(context.Background(), script.stream, base, func(ev transport.Event) error {
		if ev.Type == events.EventToolCallStart {
			return stopErr
		}
		return nil
	})
	if !errors.Is(err, stopErr) {
		t.Fatalf("Run() error = %v, want stop", err)
	}
	if steps != nil {
		t.Errorf("steps = %#v, want nil", steps)
	}
	if len(tool.arguments) != 0 {
		t.Errorf("tool arguments = %#v, want none", tool.arguments)
	}
}
