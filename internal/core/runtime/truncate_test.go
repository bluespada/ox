package runtime

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	schemaruntime "github.com/bluespada/ox/internal/schema/runtime"
	schematools "github.com/bluespada/ox/internal/schema/tools"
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

func (longStringTool) Definition() schematools.Tool {
	return schematools.Tool{Name: "long_string", Returns: schemaruntime.String()}
}

func (longStringTool) Call(context.Context, json.RawMessage) (any, error) {
	return strings.Repeat("x", 100), nil
}

func TestShouldLimitToolOutputWhenCodemodeReturnsLongString(t *testing.T) {
	options := DefaultOptions()
	options.MaxOutputChars = 30
	tool := NewCodemodeTool(&options, nil, longStringTool{})

	got, err := tool.Call(context.Background(), json.RawMessage(`{"code":"await long_string()","status":"long"}`))
	if err != nil {
		t.Fatalf("Call() error = %v", err)
	}
	if !strings.Contains(got, "Output truncated") {
		t.Fatalf("Call() = %q, want truncation notice", got)
	}
	if strings.Count(got, "x") != 30 {
		t.Fatalf("Call() kept %d x chars, want 30", strings.Count(got, "x"))
	}
}

func TestShouldSplitOutputBudgetAcrossToolCallsInOneCodemodeCall(t *testing.T) {
	options := DefaultOptions()
	options.MaxOutputChars = 30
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
	if strings.Count(got, "x") != 30 {
		t.Fatalf("Call() kept %d x chars, want 3 calls x floor(30/3)=10", strings.Count(got, "x"))
	}
	if strings.Count(got, "Output truncated") != 3 {
		t.Fatalf("Call() = %q, want 3 truncation notices", got)
	}
}
