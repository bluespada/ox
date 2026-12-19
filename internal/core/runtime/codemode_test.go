package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"reflect"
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
	if got.Description != "Execute JavaScript and return the completion value." {
		t.Errorf("Description = %q, want Execute JavaScript and return the completion value.", got.Description)
	}
	var parameters any
	if err := json.Unmarshal(got.Parameters, &parameters); err != nil {
		t.Fatalf("Parameters unmarshal error: %v", err)
	}
	want := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"code":      map[string]any{"type": "string", "description": "JavaScript source to execute."},
			"status":    map[string]any{"type": "string", "description": "Short status describing what the code does."},
			"timeoutMs": map[string]any{"type": "integer", "description": "Optional execution timeout in milliseconds."},
		},
		"required": []any{"code", "status"},
	}
	if !reflect.DeepEqual(parameters, want) {
		t.Errorf("Parameters = %#v, want %#v", parameters, want)
	}
}

func TestShouldPrintCallAndReturnCompletionValueWhenCodemodeCalled(t *testing.T) {
	var out bytes.Buffer
	tool := testCodemodeTool(&out)

	result, err := tool.Call(context.Background(), json.RawMessage(`{"code":"1 + 1","status":"adding","timeoutMs":250}`))
	if err != nil {
		t.Fatalf("Call() error = %v", err)
	}
	if result != "2" {
		t.Errorf("result = %q, want 2", result)
	}
	if got, want := out.String(), "codemode: {\"code\":\"1 + 1\",\"status\":\"adding\",\"timeoutMs\":250}\n"; got != want {
		t.Errorf("out = %q, want %q", got, want)
	}
}

func TestShouldReturnStringResultWhenCodemodeReturnsString(t *testing.T) {
	tool := testCodemodeTool(nil)

	result, err := tool.Call(context.Background(), json.RawMessage(`{"code":"\"hello\"","status":"greeting"}`))
	if err != nil {
		t.Fatalf("Call() error = %v", err)
	}
	if result != "hello" {
		t.Errorf("result = %q, want hello", result)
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

	result, err := tool.Call(context.Background(), json.RawMessage(`{"code":"1","status":"s"}`))
	if err != nil {
		t.Fatalf("Call() error = %v", err)
	}
	if result != "1" {
		t.Errorf("result = %q, want 1", result)
	}
}
