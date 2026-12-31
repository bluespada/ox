package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/bluespada/qjs"
)

// callCodemode runs code through tool wrapped so the script returns an object,
// and returns the script's value rendered the way Eval renders it: strings
// verbatim, other values as JSON.
func callCodemode(t *testing.T, tool *CodemodeTool, ctx context.Context, code string, timeoutMs int) (string, error) {
	t.Helper()
	payload := map[string]any{"code": wrapped(code), "status": "s"}
	if timeoutMs > 0 {
		payload["timeoutMs"] = timeoutMs
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("Marshal() error = %v", err)
	}
	got, err := tool.Call(ctx, raw)
	if err != nil {
		return "", err
	}
	rawValue := fieldOf(t, got, "value")
	var text string
	if json.Unmarshal([]byte(rawValue), &text) == nil {
		return text, nil
	}
	return rawValue, nil
}

func TestShouldKeepStateAcrossCallsInOneTurn(t *testing.T) {
	options := DefaultOptions()
	tool := NewCodemodeTool(&options, nil)
	t.Cleanup(tool.Close)

	if _, err := callCodemode(t, tool, context.Background(), "var a = 41; a + 1", 0); err != nil {
		t.Fatalf("first Call() error = %v", err)
	}
	got, err := callCodemode(t, tool, context.Background(), "a + 1", 0)
	if err != nil {
		t.Fatalf("second Call() error = %v", err)
	}
	if got != "42" {
		t.Fatalf("second Call() = %q, want 42", got)
	}
}

func TestShouldKeepFreshVMWhenTurnEnds(t *testing.T) {
	options := DefaultOptions()
	first := NewCodemodeTool(&options, nil)
	if _, err := callCodemode(t, first, context.Background(), "var a = 1; a", 0); err != nil {
		t.Fatalf("first Call() error = %v", err)
	}
	first.Close()

	second := NewCodemodeTool(&options, nil)
	t.Cleanup(second.Close)
	_, err := callCodemode(t, second, context.Background(), "typeof a", 0)
	if err != nil {
		t.Fatalf("second Call() error = %v", err)
	}
	if got, err := callCodemode(t, second, context.Background(), "typeof a", 0); err != nil || got != "undefined" {
		t.Fatalf("new turn saw previous state: %q err=%v", got, err)
	}
}

func TestShouldKeepStateFromTimedCallThatCompletes(t *testing.T) {
	options := DefaultOptions()
	tool := NewCodemodeTool(&options, nil)
	t.Cleanup(tool.Close)

	if _, err := callCodemode(t, tool, context.Background(), "var a = 7; a", 0); err != nil {
		t.Fatalf("first Call() error = %v", err)
	}
	got, err := callCodemode(t, tool, context.Background(), "var b = a + 1; b", 250)
	if err != nil {
		t.Fatalf("timed Call() error = %v", err)
	}
	if got != "8" {
		t.Fatalf("timed Call() = %q, want 8", got)
	}
	got, err = callCodemode(t, tool, context.Background(), "a + b", 0)
	if err != nil || got != "15" {
		t.Fatalf("Call() after timed call = %q err=%v, want 15", got, err)
	}
}

func TestShouldStartFreshVMWhenCallTimesOut(t *testing.T) {
	options := DefaultOptions()
	tool := NewCodemodeTool(&options, nil)
	t.Cleanup(tool.Close)

	if _, err := callCodemode(t, tool, context.Background(), "var a = 1; a", 0); err != nil {
		t.Fatalf("first Call() error = %v", err)
	}
	_, err := callCodemode(t, tool, context.Background(), "while (true) {}", 10)
	if !errors.Is(err, qjs.ErrExecutionTimeout) {
		t.Fatalf("Call() error = %v, want qjs.ErrExecutionTimeout", err)
	}
	got, err := callCodemode(t, tool, context.Background(), "typeof a", 0)
	if err != nil {
		t.Fatalf("Call() after timeout error = %v", err)
	}
	if got != "undefined" {
		t.Fatalf("late Call() = %q, want fresh VM without a", got)
	}
}

func TestShouldStartFreshVMWhenCallCanceled(t *testing.T) {
	options := DefaultOptions()
	tool := NewCodemodeTool(&options, nil)
	t.Cleanup(tool.Close)

	if _, err := callCodemode(t, tool, context.Background(), "var a = 1; a", 0); err != nil {
		t.Fatalf("first Call() error = %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := callCodemode(t, tool, ctx, "a", 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("Call() error = %v, want context.Canceled", err)
	}
	got, err := callCodemode(t, tool, context.Background(), "1 + 1", 0)
	if err != nil {
		t.Fatalf("Call() after canceled error = %v", err)
	}
	if got != "2" {
		t.Fatalf("Call() = %q, want 2", got)
	}
}

func TestShouldKeepRuntimeWhenJSThrows(t *testing.T) {
	options := DefaultOptions()
	tool := NewCodemodeTool(&options, nil)
	t.Cleanup(tool.Close)

	if _, err := callCodemode(t, tool, context.Background(), "var a = 1; throw new Error('boom')", 0); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("Call() error = %v, want boom", err)
	}
	got, err := callCodemode(t, tool, context.Background(), "a", 0)
	if err != nil || got != "1" {
		t.Fatalf("Call() after throw = %q err=%v, want 1", got, err)
	}
}

func TestShouldCallSavedToolFunctionWhenVMReused(t *testing.T) {
	options := DefaultOptions()
	tool := NewCodemodeTool(&options, nil, echoTool{})
	t.Cleanup(tool.Close)

	if _, err := callCodemode(t, tool, context.Background(), "globalThis.keep = echo; 1", 0); err != nil {
		t.Fatalf("first Call() error = %v", err)
	}
	got, err := callCodemode(t, tool, context.Background(), `await keep("hi")`, 0)
	if err != nil {
		t.Fatalf("second Call() error = %v", err)
	}
	if got != "hi" {
		t.Fatalf("second Call() = %q, want hi", got)
	}
}

func TestShouldReportClosedAfterCloseWhenCallRuns(t *testing.T) {
	options := DefaultOptions()
	tool := NewCodemodeTool(&options, nil)
	tool.Close()
	tool.Close()

	if _, err := callCodemode(t, tool, context.Background(), "1 + 1", 0); !errors.Is(err, ErrClosed) {
		t.Fatalf("Call() error = %v, want ErrClosed", err)
	}
}
