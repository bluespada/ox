package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bluespada/qjs"
)

type failingWriter struct {
	err error
}

func (w failingWriter) Write([]byte) (int, error) {
	return 0, w.err
}

func testCodemodeTool(out io.Writer) *CodemodeTool {
	options := DefaultOptions()
	return NewCodemodeTool(&options, out)
}

func TestShouldDescribeCodemodeToolWhenDefinitionRequested(t *testing.T) {
	tool := testCodemodeTool(nil)

	got := tool.Definition()
	if got.Name != "codemode" {
		t.Errorf("Name = %q, want codemode", got.Name)
	}
	description := strings.ToLower(got.Description)
	if !strings.Contains(description, "quickjs") || !strings.Contains(description, "vm") {
		t.Errorf("Description = %q, want QuickJS VM mentioned", got.Description)
	}
	var parameters struct {
		Type       string `json:"type"`
		Properties map[string]struct {
			Type        string `json:"type"`
			Description string `json:"description"`
			Minimum     *int   `json:"minimum"`
		} `json:"properties"`
		Required []string `json:"required"`
	}
	if err := json.Unmarshal(got.Parameters, &parameters); err != nil {
		t.Fatalf("Parameters unmarshal error: %v", err)
	}
	if parameters.Type != "object" || len(parameters.Properties) != 3 {
		t.Fatalf("Parameters = %+v, want object with 3 properties", parameters)
	}
	if len(parameters.Required) != 2 || parameters.Required[0] != "code" || parameters.Required[1] != "status" {
		t.Errorf("Required = %v, want [code status]", parameters.Required)
	}
	if got := parameters.Properties["code"].Type; got != "string" {
		t.Errorf("code type = %q, want string", got)
	}
	if got := strings.ToLower(parameters.Properties["code"].Description); !strings.Contains(got, "quickjs") {
		t.Errorf("code description = %q, want QuickJS mentioned", parameters.Properties["code"].Description)
	}
	if got := parameters.Properties["status"].Type; got != "string" {
		t.Errorf("status type = %q, want string", got)
	}
	if got := parameters.Properties["timeoutMs"].Type; got != "integer" {
		t.Errorf("timeoutMs type = %q, want integer", got)
	}
	minimum := parameters.Properties["timeoutMs"].Minimum
	if minimum == nil || *minimum != 0 {
		t.Errorf("timeoutMs minimum = %v, want 0", minimum)
	}
}

func TestShouldPrintCallAndReturnCompletionValueWhenCodemodeCalled(t *testing.T) {
	var out bytes.Buffer
	tool := testCodemodeTool(&out)

	result, err := tool.Call(context.Background(), json.RawMessage(`{"code":"return {value: 1 + 1}","status":"adding","timeoutMs":250}`))
	if err != nil {
		t.Fatalf("Call() error = %v", err)
	}
	if got := fieldOf(t, result, "value"); got != "2" {
		t.Errorf("result value = %q, want 2", got)
	}
	if got, want := out.String(), "codemode: {\"code\":\"return {value: 1 + 1}\",\"status\":\"adding\",\"timeoutMs\":250}\n"; got != want {
		t.Errorf("out = %q, want %q", got, want)
	}
}

func TestShouldReturnStringFieldWhenCodemodeReturnsString(t *testing.T) {
	tool := testCodemodeTool(nil)

	result, err := tool.Call(context.Background(), json.RawMessage(`{"code":"return {value: \"hello\"}","status":"greeting"}`))
	if err != nil {
		t.Fatalf("Call() error = %v", err)
	}
	if got := fieldOf(t, result, "value"); got != `"hello"` {
		t.Errorf("result value = %q, want \"hello\"", got)
	}
}

func TestShouldReturnErrResultNotObjectWhenCodemodeReturnsString(t *testing.T) {
	tool := testCodemodeTool(nil)

	_, err := tool.Call(context.Background(), json.RawMessage(`{"code":"\"hello\"","status":"greeting"}`))
	if !errors.Is(err, ErrResultNotObject) {
		t.Fatalf("Call() error = %v, want ErrResultNotObject", err)
	}
}

func TestShouldReturnErrResultNotObjectWhenCodemodeReturnsNothing(t *testing.T) {
	tool := testCodemodeTool(nil)

	_, err := tool.Call(context.Background(), json.RawMessage(`{"code":"1","status":"nothing"}`))
	if !errors.Is(err, ErrResultNotObject) {
		t.Fatalf("Call() error = %v, want ErrResultNotObject", err)
	}
}

func TestShouldOverrideExecutionTimeWhenTimeoutMsSet(t *testing.T) {
	options := DefaultOptions()
	options.MaxExecutionTime = 60_000
	var out bytes.Buffer
	tool := NewCodemodeTool(&options, &out)

	_, err := tool.Call(context.Background(), json.RawMessage(`{"code":"while (true) {}","status":"loop","timeoutMs":10}`))
	if !errors.Is(err, qjs.ErrExecutionTimeout) {
		t.Fatalf("Call() error = %v, want qjs.ErrExecutionTimeout", err)
	}
	if got, want := out.String(), "codemode: {\"code\":\"while (true) {}\",\"status\":\"loop\",\"timeoutMs\":10}\n"; got != want {
		t.Errorf("out = %q, want %q", got, want)
	}
}

func TestShouldUseRuntimeExecutionTimeWhenTimeoutMsOmitted(t *testing.T) {
	options := DefaultOptions()
	options.MaxExecutionTime = 10
	tool := NewCodemodeTool(&options, nil)

	_, err := tool.Call(context.Background(), json.RawMessage(`{"code":"while (true) {}","status":"loop"}`))
	if !errors.Is(err, qjs.ErrExecutionTimeout) {
		t.Fatalf("Call() error = %v, want qjs.ErrExecutionTimeout", err)
	}
}

func TestShouldReturnExecutionErrorWhenCodemodeThrows(t *testing.T) {
	tool := testCodemodeTool(nil)

	result, err := tool.Call(context.Background(), json.RawMessage(`{"code":"throw new Error(\"boom\")","status":"fail"}`))
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("Call() error = %v, want error containing boom", err)
	}
	if result != "" {
		t.Errorf("result = %q, want empty", result)
	}
}

func TestShouldReturnContextErrorWhenCodemodeContextCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	tool := testCodemodeTool(nil)

	_, err := tool.Call(ctx, json.RawMessage(`{"code":"1","status":"s"}`))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Call() error = %v, want context.Canceled", err)
	}
}

func TestShouldReturnInvalidArgumentsErrorWhenCodemodeArgumentsMalformed(t *testing.T) {
	var out bytes.Buffer
	tool := testCodemodeTool(&out)

	result, err := tool.Call(context.Background(), json.RawMessage(`{"code":`))
	if !errors.Is(err, ErrInvalidToolArguments) {
		t.Fatalf("Call() error = %v, want ErrInvalidToolArguments", err)
	}
	if result != "" {
		t.Errorf("result = %q, want empty", result)
	}
	if got, want := out.String(), "codemode: {\"code\":\n"; got != want {
		t.Errorf("out = %q, want %q", got, want)
	}
}

func TestShouldReturnInvalidArgumentsErrorWhenCodemodeArgumentsEmpty(t *testing.T) {
	tool := testCodemodeTool(nil)

	_, err := tool.Call(context.Background(), json.RawMessage(``))
	if !errors.Is(err, ErrInvalidToolArguments) {
		t.Fatalf("Call() error = %v, want ErrInvalidToolArguments", err)
	}
}

func TestShouldReturnInvalidArgumentsErrorWhenCodeMissing(t *testing.T) {
	tool := testCodemodeTool(nil)

	_, err := tool.Call(context.Background(), json.RawMessage(`{"status":"s"}`))
	if err == nil || err.Error() != "runtime: invalid tool arguments: code is required" {
		t.Fatalf("Call() error = %v, want runtime: invalid tool arguments: code is required", err)
	}
}

func TestShouldReturnInvalidArgumentsErrorWhenStatusMissing(t *testing.T) {
	tool := testCodemodeTool(nil)

	_, err := tool.Call(context.Background(), json.RawMessage(`{"code":"1"}`))
	if err == nil || err.Error() != "runtime: invalid tool arguments: status is required" {
		t.Fatalf("Call() error = %v, want runtime: invalid tool arguments: status is required", err)
	}
}

func TestShouldReturnInvalidArgumentsErrorWhenTimeoutMsNegative(t *testing.T) {
	tool := testCodemodeTool(nil)

	_, err := tool.Call(context.Background(), json.RawMessage(`{"code":"1","status":"s","timeoutMs":-1}`))
	if err == nil || err.Error() != "runtime: invalid tool arguments: timeoutMs must be non-negative" {
		t.Fatalf("Call() error = %v, want runtime: invalid tool arguments: timeoutMs must be non-negative", err)
	}
}

func TestShouldReturnInvalidArgumentsErrorWhenCodemodeObjectEmpty(t *testing.T) {
	tool := testCodemodeTool(nil)

	_, err := tool.Call(context.Background(), json.RawMessage(`{}`))
	if err == nil || err.Error() != "runtime: invalid tool arguments: code is required" {
		t.Fatalf("Call() error = %v, want runtime: invalid tool arguments: code is required", err)
	}
}

func TestShouldReturnWriteErrorWhenCodemodePrintFails(t *testing.T) {
	writeErr := errors.New("write failed")
	tool := testCodemodeTool(failingWriter{err: writeErr})

	result, err := tool.Call(context.Background(), json.RawMessage(`{"code":"1","status":"s"}`))
	if !errors.Is(err, writeErr) {
		t.Fatalf("Call() error = %v, want write failed", err)
	}
	if result != "" {
		t.Errorf("result = %q, want empty", result)
	}
}

func TestShouldEvaluateCodeWhenCodemodeWriterNil(t *testing.T) {
	tool := testCodemodeTool(nil)

	result, err := tool.Call(context.Background(), json.RawMessage(`{"code":"return {value: 1}","status":"s"}`))
	if err != nil {
		t.Fatalf("Call() error = %v", err)
	}
	if got := fieldOf(t, result, "value"); got != "1" {
		t.Errorf("result value = %q, want 1", got)
	}
}

func TestShouldReturnRuntimeCreateErrorWhenCodemodeCacheDirIsFile(t *testing.T) {
	dir := t.TempDir()
	cachePath := filepath.Join(dir, "cache")
	if err := os.WriteFile(cachePath, []byte("file"), 0o600); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
	options := DefaultOptions()
	options.DisableBuildCache = false
	options.CacheDir = cachePath
	tool := NewCodemodeTool(&options, nil)

	result, err := tool.Call(context.Background(), json.RawMessage(`{"code":"return {value: 1}","status":"s"}`))
	if err == nil || !strings.Contains(err.Error(), "runtime: create:") {
		t.Fatalf("Call() error = %v, want runtime create error", err)
	}
	if result != "" {
		t.Fatalf("result = %q, want empty", result)
	}
}
