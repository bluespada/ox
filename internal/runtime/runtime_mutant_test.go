package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/bluespada/qjs"
)

// Mutant tests pin the Call lifecycle decisions around the reused VM. Each
// names the production mutation it kills.

func TestShouldKeepRuntimeWhenJSThrowsOrdinaryError(t *testing.T) {
	tool := testCodemodeTool(nil)
	t.Cleanup(tool.Close)
	if _, err := callCodemode(t, tool, context.Background(), "var a = 1; a", 0); err != nil {
		t.Fatalf("first Call() error = %v", err)
	}
	first := tool.currentRuntime()
	if _, err := callCodemode(t, tool, context.Background(), "throw new Error('plain')", 0); err == nil {
		t.Fatal("throwing Call() error = nil, want error")
	}
	if tool.currentRuntime() != first {
		t.Error("tool.currentRuntime() was replaced after an ordinary JS throw; dropping the drop condition to err != nil fails here")
	}
}

func TestShouldKeepParentDeadlineErrorWhenTimeoutMsIsLonger(t *testing.T) {
	tool := testCodemodeTool(nil)
	t.Cleanup(tool.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 25_000_000)
	t.Cleanup(cancel)

	_, err := callCodemode(t, tool, ctx, "while(true){}", 60_000)
	if err == nil {
		t.Fatal("Call() error = nil, want parent deadline error")
	}
	if strings.Contains(err.Error(), "JavaScript execution exceeded") {
		t.Errorf("Call() error = %q, want parent deadline reported, not timeoutMs; removing the ctx.Err()==nil guard fails here", err)
	}
}

func TestShouldAcceptZeroTimeoutMsWhenParentIsAlive(t *testing.T) {
	tool := testCodemodeTool(nil)
	t.Cleanup(tool.Close)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	raw, _ := json.Marshal(map[string]any{"code": wrapped("1+1"), "status": "zero", "timeoutMs": 0})
	got, err := tool.Call(ctx, raw)
	if err != nil {
		t.Fatalf("Call(timeoutMs=0) error = %v, want success; changing timeoutMs>0 to timeoutMs>=0 fails here", err)
	}
	if value := fieldOf(t, got, "value"); value != "2" {
		t.Errorf("Call(timeoutMs=0) value = %q, want 2", value)
	}
}

func TestShouldDropRuntimeWhenParentDeadlineExceededDuringCall(t *testing.T) {
	tool := testCodemodeTool(nil)
	t.Cleanup(tool.Close)
	if _, err := callCodemode(t, tool, context.Background(), "var a = 1", 0); err != nil {
		t.Fatalf("first Call() error = %v", err)
	}
	first := tool.currentRuntime()
	ctx, cancel := context.WithTimeout(context.Background(), 25_000_000)
	t.Cleanup(cancel)
	if _, err := callCodemode(t, tool, ctx, "while(true){}", 0); err == nil {
		t.Fatal("Call() error = nil, want parent deadline error")
	}
	if tool.currentRuntime() == first {
		t.Error("tool.currentRuntime() kept after parent deadline; removing runCtx.Err() from the drop condition fails here")
	}
}

func TestShouldReportTimeoutErrorWhenTimeoutMsFires(t *testing.T) {
	tool := testCodemodeTool(nil)
	t.Cleanup(tool.Close)

	_, err := callCodemode(t, tool, context.Background(), "while(true){}", 10)
	if !errors.Is(err, qjs.ErrExecutionTimeout) {
		t.Fatalf("Call() error = %v, want qjs.ErrExecutionTimeout", err)
	}
	if !strings.Contains(err.Error(), "exceeded 10ms") {
		t.Errorf("Call() error = %q, want it to name timeoutMs=10", err)
	}
}

func TestShouldRejectPromiseWithToolErrorNameWhenToolFails(t *testing.T) {
	options := DefaultOptions()
	withFailing := NewCodemodeTool(&options, nil, failingTool{})
	t.Cleanup(withFailing.Close)

	_, err := callCodemode(t, withFailing, context.Background(), "await failing()", 0)
	if err == nil {
		t.Fatal("Call() error = nil, want the tool error")
	}
	if !strings.Contains(err.Error(), "boom") {
		t.Fatalf("Call() error = %q, want it to carry the tool error boom; dropping the rejectPromise path fails here", err)
	}
}
