package agent

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/bluespada/ox/internal/protocol"
)

func TestShouldStopAfterResponseWhenToolUseHasNoToolCalls(t *testing.T) {
	script := &streamScript{events: [][]protocol.Event{{
		doneMessage(&protocol.AssistantMessage{Text: "done", StopReason: protocol.StopReasonToolUse}),
	}}}
	base := &protocol.Request{Messages: []protocol.Message{{Role: protocol.RoleUser, Text: "hi"}}}

	steps, err := New("", &Options{Tools: []ModelTool{&fakeTool{definition: protocol.ToolDefinition{Name: "codemode"}}}}).Run(context.Background(), script.stream, base, nil)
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
	first := protocol.ToolCall{ID: "c1", Name: "codemode", Arguments: json.RawMessage(`{"code":"1","status":"one"}`)}
	second := protocol.ToolCall{ID: "c2", Name: "codemode", Arguments: json.RawMessage(`{"code":"2","status":"two"}`)}
	tool := &fakeTool{definition: protocol.ToolDefinition{Name: "codemode"}, results: []string{"ok", "ok"}}
	script := &streamScript{events: [][]protocol.Event{
		{doneMessage(&protocol.AssistantMessage{StopReason: protocol.StopReasonToolUse, ToolCalls: []protocol.ToolCall{first}})},
		{doneMessage(&protocol.AssistantMessage{StopReason: protocol.StopReasonToolUse, ToolCalls: []protocol.ToolCall{second}})},
		{doneMessage(&protocol.AssistantMessage{Text: "final", StopReason: protocol.StopReasonStop})},
	}}
	base := &protocol.Request{Messages: []protocol.Message{{Role: protocol.RoleUser, Text: "hi"}}}

	steps, err := New("", &Options{Tools: []ModelTool{tool}}).Run(context.Background(), script.stream, base, nil)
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
	want := []protocol.Message{
		{Role: protocol.RoleUser, Text: "hi"},
		{Role: protocol.RoleAssistant, ToolCalls: []protocol.ToolCall{first}},
		{Role: protocol.RoleTool, ToolCallID: "c1", ToolName: "codemode", Text: "ok"},
		{Role: protocol.RoleAssistant, ToolCalls: []protocol.ToolCall{second}},
		{Role: protocol.RoleTool, ToolCallID: "c2", ToolName: "codemode", Text: "ok"},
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
	call := protocol.ToolCall{ID: "c1", Name: "calc", Arguments: json.RawMessage(`{}`)}
	tool := &fakeTool{definition: protocol.ToolDefinition{Name: "calc"}, results: []string{"42"}}
	script := &streamScript{events: [][]protocol.Event{
		{doneMessage(&protocol.AssistantMessage{StopReason: protocol.StopReasonToolUse, ToolCalls: []protocol.ToolCall{call}})},
		{doneMessage(&protocol.AssistantMessage{Text: "done", StopReason: protocol.StopReasonStop})},
	}}
	base := &protocol.Request{Messages: []protocol.Message{{Role: protocol.RoleUser, Text: "hi"}}}
	stopErr := errors.New("stop")

	steps, err := New("", &Options{Tools: []ModelTool{tool}}).Run(context.Background(), script.stream, base, func(ev protocol.Event) error {
		if ev.Type == protocol.EventToolCallStart {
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
