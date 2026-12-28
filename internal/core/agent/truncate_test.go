package agent

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bluespada/ox/internal/protocol"
	"github.com/bluespada/ox/internal/runtime"
)

func TestShouldTruncateToolMessageWhenSendingToProvider(t *testing.T) {
	runtimeDir := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", runtimeDir)
	long := strings.Repeat("x", 100)
	call := protocol.ToolCall{ID: "c1", Name: "codemode", Arguments: json.RawMessage(`{"code":"1","status":"s"}`)}
	tool := &fakeTool{definition: protocol.ToolDefinition{Name: "codemode"}, results: []string{long}}
	script := &streamScript{events: [][]protocol.Event{
		{doneMessage(&protocol.AssistantMessage{StopReason: protocol.StopReasonToolUse, ToolCalls: []protocol.ToolCall{call}})},
		{doneMessage(&protocol.AssistantMessage{Text: "done", StopReason: protocol.StopReasonStop})},
	}}
	base := &protocol.Request{Messages: []protocol.Message{{Role: protocol.RoleUser, Text: "hi"}}}
	a := New("", &Options{Tools: []ModelTool{tool}, MaxOutputChars: 10})

	steps, err := a.Run(context.Background(), script.stream, base, nil)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if len(script.requests) != 2 {
		t.Fatalf("provider requests = %d, want 2", len(script.requests))
	}
	sent := script.requests[1].Messages[2]
	if sent.Role != protocol.RoleTool {
		t.Fatalf("sent message role = %q, want tool", sent.Role)
	}
	if !strings.HasPrefix(sent.Text, strings.Repeat("x", 10)) || !strings.Contains(sent.Text, "Output truncated") {
		t.Fatalf("sent tool text = %q, want 10 x chars and notice", sent.Text)
	}
	if steps[1].Message.Text != long {
		t.Fatalf("step text = %q, want full result", steps[1].Message.Text)
	}
	spill := filepath.Join(runtimeDir, "ox", "tools-call-id", "c1", "codemode.log")
	if !strings.Contains(sent.Text, spill) {
		t.Fatalf("sent tool text = %q, want the spill path %s", sent.Text, spill)
	}
	data, err := os.ReadFile(spill)
	if err != nil {
		t.Fatalf("ReadFile(%s) error = %v", spill, err)
	}
	if string(data) != long {
		t.Fatalf("spill content = %q, want the full result", data)
	}
	if base.Messages[0].Text != "hi" || len(base.Messages) != 1 {
		t.Errorf("base request mutated: %#v", base.Messages)
	}
}

func TestShouldKeepTranscriptFullWhenToolResultTruncated(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	long := strings.Repeat("x", 100)
	call := protocol.ToolCall{ID: "c1", Name: "codemode", Arguments: json.RawMessage(`{"code":"1","status":"s"}`)}
	tool := &fakeTool{definition: protocol.ToolDefinition{Name: "codemode"}, results: []string{long}}
	script := &streamScript{events: [][]protocol.Event{
		{doneMessage(&protocol.AssistantMessage{StopReason: protocol.StopReasonToolUse, ToolCalls: []protocol.ToolCall{call}})},
		{doneMessage(&protocol.AssistantMessage{Text: "done", StopReason: protocol.StopReasonStop})},
	}}
	base := &protocol.Request{Messages: []protocol.Message{{Role: protocol.RoleUser, Text: "hi"}}}
	a := New("", &Options{Tools: []ModelTool{tool}, MaxOutputChars: 10})

	steps, err := a.Run(context.Background(), script.stream, base, nil)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if steps[1].Message.Text != long {
		t.Fatalf("steps tool text = %q, want full result", steps[1].Message.Text)
	}
}

func TestShouldTruncateEveryToolMessageWhenSendingToProvider(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	long := strings.Repeat("x", 100)
	first := protocol.ToolCall{ID: "c1", Name: "codemode", Arguments: json.RawMessage(`{"code":"1","status":"s"}`)}
	second := protocol.ToolCall{ID: "c2", Name: "codemode", Arguments: json.RawMessage(`{"code":"2","status":"s"}`)}
	tool := &fakeTool{definition: protocol.ToolDefinition{Name: "codemode"}, results: []string{long, long}}
	script := &streamScript{events: [][]protocol.Event{
		{doneMessage(&protocol.AssistantMessage{StopReason: protocol.StopReasonToolUse, ToolCalls: []protocol.ToolCall{first, second}})},
		{doneMessage(&protocol.AssistantMessage{Text: "done", StopReason: protocol.StopReasonStop})},
	}}
	base := &protocol.Request{Messages: []protocol.Message{{Role: protocol.RoleUser, Text: "hi"}}}
	a := New("", &Options{Tools: []ModelTool{tool}, MaxOutputChars: 10})

	if _, err := a.Run(context.Background(), script.stream, base, nil); err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	for i, msg := range script.requests[1].Messages {
		if msg.Role != protocol.RoleTool {
			continue
		}
		if !strings.HasPrefix(msg.Text, strings.Repeat("x", 10)) {
			t.Fatalf("message %d = %q, want 10 x chars", i, msg.Text)
		}
	}
}

func TestShouldLeaveToolOutputUnchangedWhenMaxOutputCharsNegative(t *testing.T) {
	long := strings.Repeat("x", 100)
	call := protocol.ToolCall{ID: "c1", Name: "codemode", Arguments: json.RawMessage(`{"code":"1","status":"s"}`)}
	tool := &fakeTool{definition: protocol.ToolDefinition{Name: "codemode"}, results: []string{long}}
	script := &streamScript{events: [][]protocol.Event{
		{doneMessage(&protocol.AssistantMessage{StopReason: protocol.StopReasonToolUse, ToolCalls: []protocol.ToolCall{call}})},
		{doneMessage(&protocol.AssistantMessage{Text: "done", StopReason: protocol.StopReasonStop})},
	}}
	base := &protocol.Request{Messages: []protocol.Message{{Role: protocol.RoleUser, Text: "hi"}}}
	a := New("", &Options{Tools: []ModelTool{tool}, MaxOutputChars: -1})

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
