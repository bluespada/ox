package runtime

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bluespada/ox/internal/protocol"
	"github.com/bluespada/ox/internal/tools"
)

func TestShouldKeepHeadAndNoticeWhenTruncatingHead(t *testing.T) {
	got := TruncateHead("abcdefghij", 5)
	if !got.Truncated || got.TotalChars != 10 || got.OutputChars != 5 || got.MaxChars != 5 {
		t.Fatalf("TruncateHead() = %+v, want truncated with total 10", got)
	}
	if !strings.HasPrefix(got.Content, "abcde") {
		t.Fatalf("Content = %q, want prefix abcde", got.Content)
	}
	if !strings.Contains(got.Content, "Output truncated") {
		t.Fatalf("Content = %q, want truncation notice", got.Content)
	}
}

func TestShouldKeepTailAndNoticeWhenTruncatingTail(t *testing.T) {
	got := TruncateTail("abcdefghij", 5)
	if !got.Truncated || got.OutputChars != 5 || !strings.HasSuffix(got.Content, "fghij") {
		t.Fatalf("TruncateTail() = %+v, want suffix fghij", got)
	}
}

func TestShouldReturnUnchangedWhenTextFitsLimit(t *testing.T) {
	got := TruncateHead("abc", 5)
	if got.Truncated || got.Content != "abc" {
		t.Fatalf("TruncateHead() = %+v, want unchanged abc", got)
	}
}

func TestShouldCountRunesWhenTextIsMultibyte(t *testing.T) {
	got := TruncateHead("你好世界你好", 3)
	if !got.Truncated || got.TotalChars != 6 || got.OutputChars != 3 {
		t.Fatalf("TruncateHead() = %+v, want total 6 output 3", got)
	}
	if !strings.HasPrefix(got.Content, "你好世") {
		t.Fatalf("Content = %q, want prefix 你好世", got.Content)
	}
}

type limitedResult struct {
	Stdout string `json:"stdout"`
	Stderr string `json:"stderr"`
	Code   int    `json:"code"`
}

func TestShouldTruncateHeadOfTopLevelStringWhenLimitingOutput(t *testing.T) {
	got := LimitToolOutput("abcdefghij", 5).(string)
	if !strings.HasPrefix(got, "abcde") || !strings.Contains(got, "Output truncated") {
		t.Fatalf("LimitToolOutput() = %q, want truncated head", got)
	}
}

func TestShouldTruncateTailOfStructFieldsWhenLimitingOutput(t *testing.T) {
	limited := LimitToolOutput(limitedResult{Stdout: "abcdefghij", Stderr: "1234567890", Code: 3}, 5)
	got, ok := limited.(limitedResult)
	if !ok {
		t.Fatalf("LimitToolOutput() = %T, want limitedResult", limited)
	}
	if !strings.HasSuffix(got.Stdout, "fghij") || !strings.HasSuffix(got.Stderr, "67890") {
		t.Fatalf("fields = %q/%q, want tail kept", got.Stdout, got.Stderr)
	}
	if got.Code != 3 {
		t.Fatalf("Code = %d, want 3", got.Code)
	}
}

type longStringTool struct{}

func (longStringTool) Definition() tools.FunctionDefinition {
	return tools.FunctionDefinition{Name: "long_string", Returns: protocol.String()}
}

func (longStringTool) Call(context.Context, json.RawMessage) (any, error) {
	return strings.Repeat("x", 100), nil
}

func TestShouldReturnFullToolOutputWhenCodemodeExceedsOutputLimit(t *testing.T) {
	options := DefaultOptions()
	tool := NewCodemodeTool(&options, nil, longStringTool{})

	got, err := tool.Call(context.Background(), json.RawMessage(`{"code":"await long_string()","status":"long"}`))
	if err != nil {
		t.Fatalf("Call() error = %v", err)
	}
	if strings.Count(got, "x") != 100 || strings.Contains(got, "Output truncated") {
		t.Fatalf("Call() = %q, want full 100 x chars untruncated", got)
	}
}

func TestShouldReturnFullToolOutputsWhenCodemodeCallExceedsOutputLimit(t *testing.T) {
	options := DefaultOptions()
	tool := NewCodemodeTool(&options, nil, longStringTool{})

	code := `[await long_string(), await long_string(), await long_string()]`
	raw, err := json.Marshal(map[string]string{"code": code, "status": "three calls"})
	if err != nil {
		t.Fatalf("Marshal() error = %v", err)
	}
	got, err := tool.Call(context.Background(), raw)
	if err != nil {
		t.Fatalf("Call() error = %v", err)
	}
	if strings.Count(got, "x") != 300 || strings.Contains(got, "Output truncated") {
		t.Fatalf("Call() = %q, want full 300 x chars untruncated", got)
	}
}

func TestShouldSpillTruncatedToolOutputToTheCallLog(t *testing.T) {
	runtimeDir := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", runtimeDir)
	full := strings.Repeat("y", 40)
	messages := []protocol.Message{
		{Role: protocol.RoleUser, Text: "hi"},
		{Role: protocol.RoleTool, ToolCallID: "call-7", ToolName: "grep", Text: full},
	}

	out := LimitToolMessages(messages, 10)
	got := out[1].Text
	spill := filepath.Join(runtimeDir, "ox", "tools-call-id", "call-7", "grep.log")
	if !strings.HasPrefix(got, strings.Repeat("y", 10)) || !strings.Contains(got, "read "+spill+" for the full output") {
		t.Fatalf("limited text = %q, want 10 y chars and the spill path %s", got, spill)
	}
	data, err := os.ReadFile(spill)
	if err != nil {
		t.Fatalf("ReadFile(%s) error = %v", spill, err)
	}
	if string(data) != full {
		t.Fatalf("spill content = %q, want the full result", data)
	}
	if messages[1].Text != full {
		t.Fatalf("input message text = %q, want it untouched", messages[1].Text)
	}
}

func TestShouldKeepFunctionsOfOneCallInSeparateLogFiles(t *testing.T) {
	runtimeDir := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", runtimeDir)
	messages := []protocol.Message{
		{Role: protocol.RoleTool, ToolCallID: "call-9", ToolName: "grep", Text: strings.Repeat("a", 30)},
		{Role: protocol.RoleTool, ToolCallID: "call-9", ToolName: "find", Text: strings.Repeat("b", 30)},
	}

	LimitToolMessages(messages, 10)
	for name, want := range map[string]string{"grep.log": strings.Repeat("a", 30), "find.log": strings.Repeat("b", 30)} {
		path := filepath.Join(runtimeDir, "ox", "tools-call-id", "call-9", name)
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("ReadFile(%s) error = %v", path, err)
		}
		if string(data) != want {
			t.Fatalf("%s content = %q, want %q", name, data, want)
		}
	}
}

func TestShouldNotSpillToolOutputWhenItFits(t *testing.T) {
	runtimeDir := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", runtimeDir)
	messages := []protocol.Message{{Role: protocol.RoleTool, ToolCallID: "call-1", ToolName: "read", Text: "short"}}

	out := LimitToolMessages(messages, 10)
	if out[0].Text != "short" {
		t.Fatalf("limited text = %q, want short", out[0].Text)
	}
	entries, err := os.ReadDir(filepath.Join(runtimeDir, "ox"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatalf("ReadDir error = %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("runtime dir entries = %v, want no spill for a fitting output", entries)
	}
}
