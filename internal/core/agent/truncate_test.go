package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/bluespada/ox/internal/core/runtime"
	"github.com/bluespada/ox/internal/schema/transport"
)

func TestShouldTruncateToolMessageWhenSendingToProvider(t *testing.T) {
	long := strings.Repeat("x", 100)
	call := transport.ToolCall{ID: "c1", Name: "codemode", Arguments: json.RawMessage(`{"code":"1","status":"s"}`)}
	tool := &fakeTool{definition: transport.Tool{Name: "codemode"}, results: []string{long}}
	script := &streamScript{events: [][]transport.Event{
		{doneMessage(&transport.AssistantMessage{StopReason: transport.StopReasonToolUse, ToolCalls: []transport.ToolCall{call}})},
		{doneMessage(&transport.AssistantMessage{Text: "done", StopReason: transport.StopReasonStop})},
	}}
	base := &transport.Request{Messages: []transport.Message{{Role: transport.RoleUser, Text: "hi"}}}
	a := New("", Options{Tools: []Tool{tool}, MaxOutputChars: 10})

	steps, err := a.Run(context.Background(), script.stream, base, nil)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if len(script.requests) != 2 {
		t.Fatalf("provider requests = %d, want 2", len(script.requests))
	}
	sent := script.requests[1].Messages[2]
	if sent.Role != transport.RoleTool {
		t.Fatalf("sent message role = %q, want tool", sent.Role)
	}
	if strings.Count(sent.Text, "x") != 10 || !strings.Contains(sent.Text, "Output truncated") {
		t.Fatalf("sent tool text = %q, want 10 x chars and notice", sent.Text)
	}
	if steps[1].Message.Text != long {
		t.Fatalf("step text = %q, want full result", steps[1].Message.Text)
	}
	if base.Messages[0].Text != "hi" || len(base.Messages) != 1 {
		t.Errorf("base request mutated: %#v", base.Messages)
	}
}

func TestShouldKeepTranscriptFullWhenToolResultTruncated(t *testing.T) {
	long := strings.Repeat("x", 100)
	call := transport.ToolCall{ID: "c1", Name: "codemode", Arguments: json.RawMessage(`{"code":"1","status":"s"}`)}
	tool := &fakeTool{definition: transport.Tool{Name: "codemode"}, results: []string{long}}
	script := &streamScript{events: [][]transport.Event{
		{doneMessage(&transport.AssistantMessage{StopReason: transport.StopReasonToolUse, ToolCalls: []transport.ToolCall{call}})},
		{doneMessage(&transport.AssistantMessage{Text: "done", StopReason: transport.StopReasonStop})},
	}}
	base := &transport.Request{Messages: []transport.Message{{Role: transport.RoleUser, Text: "hi"}}}
	a := New("", Options{Tools: []Tool{tool}, MaxOutputChars: 10})

	steps, err := a.Run(context.Background(), script.stream, base, nil)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if steps[1].Message.Text != long {
		t.Fatalf("steps tool text = %q, want full result", steps[1].Message.Text)
	}
}

func TestShouldTruncateEveryToolMessageWhenSendingToProvider(t *testing.T) {
	long := strings.Repeat("x", 100)
	first := transport.ToolCall{ID: "c1", Name: "codemode", Arguments: json.RawMessage(`{"code":"1","status":"s"}`)}
	second := transport.ToolCall{ID: "c2", Name: "codemode", Arguments: json.RawMessage(`{"code":"2","status":"s"}`)}
	tool := &fakeTool{definition: transport.Tool{Name: "codemode"}, results: []string{long, long}}
	script := &streamScript{events: [][]transport.Event{
		{doneMessage(&transport.AssistantMessage{StopReason: transport.StopReasonToolUse, ToolCalls: []transport.ToolCall{first, second}})},
		{doneMessage(&transport.AssistantMessage{Text: "done", StopReason: transport.StopReasonStop})},
	}}
	base := &transport.Request{Messages: []transport.Message{{Role: transport.RoleUser, Text: "hi"}}}
	a := New("", Options{Tools: []Tool{tool}, MaxOutputChars: 10})

	if _, err := a.Run(context.Background(), script.stream, base, nil); err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	for i, msg := range script.requests[1].Messages {
		if msg.Role != transport.RoleTool {
			continue
		}
		if strings.Count(msg.Text, "x") != 10 {
			t.Fatalf("message %d = %q, want 10 x chars", i, msg.Text)
		}
	}
}

func TestShouldLeaveToolOutputUnchangedWhenMaxOutputCharsNegative(t *testing.T) {
	long := strings.Repeat("x", 100)
	call := transport.ToolCall{ID: "c1", Name: "codemode", Arguments: json.RawMessage(`{"code":"1","status":"s"}`)}
	tool := &fakeTool{definition: transport.Tool{Name: "codemode"}, results: []string{long}}
	script := &streamScript{events: [][]transport.Event{
		{doneMessage(&transport.AssistantMessage{StopReason: transport.StopReasonToolUse, ToolCalls: []transport.ToolCall{call}})},
		{doneMessage(&transport.AssistantMessage{Text: "done", StopReason: transport.StopReasonStop})},
	}}
	base := &transport.Request{Messages: []transport.Message{{Role: transport.RoleUser, Text: "hi"}}}
	a := New("", Options{Tools: []Tool{tool}, MaxOutputChars: -1})

	if _, err := a.Run(context.Background(), script.stream, base, nil); err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if got := script.requests[1].Messages[2].Text; got != long {
		t.Fatalf("sent tool text = %q, want full result", got)
	}
}

func TestShouldTruncateByRunesWhenTextIsMultibyte(t *testing.T) {
	got := runtime.TruncateHead("你好世界你好", 3).Content
	if !strings.HasPrefix(got, "你好世") || !strings.Contains(got, "Output truncated") {
		t.Fatalf("truncateHead() = %q, want prefix 你好世 and notice", got)
	}
}

func TestShouldNotTruncateWhenTextFitsLimit(t *testing.T) {
	if got := runtime.TruncateHead("abc", 5).Content; got != "abc" {
		t.Fatalf("truncateHead() = %q, want abc", got)
	}
}
