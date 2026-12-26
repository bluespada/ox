package shell

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/bluespada/ox/internal/tools"
)

func callShell(t *testing.T, tool tools.Function, raw string) (Result, error) {
	t.Helper()
	result, err := tool.Call(context.Background(), json.RawMessage(raw))
	if err != nil {
		return Result{}, err
	}
	typed, ok := result.(Result)
	if !ok {
		t.Fatalf("Call() result = %T, want shell.Result", result)
	}
	return typed, nil
}

func TestShouldReturnStdoutAndExitCodeWhenShellRuns(t *testing.T) {
	list := New(t.TempDir(), "/bin/sh")
	tool := list[0]

	got, err := callShell(t, tool, `{"command":"printf hello"}`)
	if err != nil {
		t.Fatalf("Call() error = %v", err)
	}
	if got.Stdout != "hello" || got.Stderr != "" {
		t.Fatalf("stdout/stderr = %q/%q, want hello and empty", got.Stdout, got.Stderr)
	}
	if got.ExitCode == nil || *got.ExitCode != 0 {
		t.Fatalf("ExitCode = %v, want 0", got.ExitCode)
	}
	if got.Running {
		t.Fatal("Running = true, want false")
	}
}

func TestShouldReturnSeparateStderrWhenCommandWritesToStderr(t *testing.T) {
	list := New(t.TempDir(), "/bin/sh")
	tool := list[0]

	got, err := callShell(t, tool, `{"command":"printf out; printf err >&2"}`)
	if err != nil {
		t.Fatalf("Call() error = %v", err)
	}
	if got.Stdout != "out" || got.Stderr != "err" {
		t.Fatalf("stdout/stderr = %q/%q, want out/err", got.Stdout, got.Stderr)
	}
}

func TestShouldReturnExitCodeWhenCommandExitsNonZero(t *testing.T) {
	list := New(t.TempDir(), "/bin/sh")
	tool := list[0]

	got, err := callShell(t, tool, `{"command":"printf boom; exit 3"}`)
	if err != nil {
		t.Fatalf("Call() error = %v", err)
	}
	if got.ExitCode == nil || *got.ExitCode != 3 {
		t.Fatalf("ExitCode = %v, want 3", got.ExitCode)
	}
	if got.Stdout != "boom" {
		t.Fatalf("Stdout = %q, want boom", got.Stdout)
	}
}

func TestShouldMarkTimedOutWhenCommandExceedsTimeout(t *testing.T) {
	list := New(t.TempDir(), "/bin/sh")
	tool := list[0]

	got, err := callShell(t, tool, `{"command":"sleep 5","timeout":1}`)
	if err != nil {
		t.Fatalf("Call() error = %v", err)
	}
	if !got.TimedOut {
		t.Fatalf("TimedOut = false, want true")
	}
}

func TestShouldReturnRunningStatusWithoutBlockingWhenShellOutputCalled(t *testing.T) {
	list := New(t.TempDir(), "/bin/sh")
	shellFunction, outputFunction, killFunction := list[0], list[1], list[2]

	started, err := callShell(t, shellFunction, `{"command":"sleep 5","background":true}`)
	if err != nil {
		t.Fatalf("shell Call() error = %v", err)
	}
	if started.ID == "" || !started.Running {
		t.Fatalf("started = %+v, want id and running", started)
	}
	raw, err := json.Marshal(map[string]string{"id": started.ID})
	if err != nil {
		t.Fatalf("Marshal() error = %v", err)
	}
	got, err := outputFunction.Call(context.Background(), raw)
	if err != nil {
		t.Fatalf("shell_output Call() error = %v", err)
	}
	result := got.(Result)
	if !result.Running || result.ExitCode != nil {
		t.Fatalf("shell_output = %+v, want running without exit code", result)
	}
	if _, err := killFunction.Call(context.Background(), raw); err != nil {
		t.Fatalf("shell_kill Call() error = %v", err)
	}
}

func TestShouldReturnAccumulatedOutputWhenBackgroundCommandExits(t *testing.T) {
	list := New(t.TempDir(), "/bin/sh")
	shellFunction, outputFunction := list[0], list[1]

	started, err := callShell(t, shellFunction, `{"command":"printf ready","background":true}`)
	if err != nil {
		t.Fatalf("shell Call() error = %v", err)
	}
	got := waitForExit(t, outputFunction, started.ID)
	if got.Stdout != "ready" || got.Running {
		t.Fatalf("shell_output = %+v, want stdout ready and not running", got)
	}
	if got.ExitCode == nil || *got.ExitCode != 0 {
		t.Fatalf("ExitCode = %v, want 0", got.ExitCode)
	}
}

func TestShouldStopBackgroundCommandWhenShellKillCalled(t *testing.T) {
	list := New(t.TempDir(), "/bin/sh")
	shellFunction, killFunction := list[0], list[2]

	started, err := callShell(t, shellFunction, `{"command":"sleep 5","background":true}`)
	if err != nil {
		t.Fatalf("shell Call() error = %v", err)
	}
	raw, err := json.Marshal(map[string]string{"id": started.ID})
	if err != nil {
		t.Fatalf("Marshal() error = %v", err)
	}
	result, err := killFunction.Call(context.Background(), raw)
	if err != nil {
		t.Fatalf("shell_kill Call() error = %v", err)
	}
	got := result.(Result)
	if got.Running || got.ExitCode == nil || *got.ExitCode != -1 {
		t.Fatalf("shell_kill = %+v, want exited -1", got)
	}
}

func TestShouldRejectUnknownIDWhenShellOutputCalled(t *testing.T) {
	list := New(t.TempDir(), "/bin/sh")
	tool := list[1]

	_, err := tool.Call(context.Background(), json.RawMessage(`{"id":"missing"}`))
	if err == nil || !strings.Contains(err.Error(), "unknown id") {
		t.Fatalf("Call() error = %v, want unknown id error", err)
	}
}

func TestShouldRejectUnknownIDWhenShellKillCalled(t *testing.T) {
	list := New(t.TempDir(), "/bin/sh")
	tool := list[2]

	_, err := tool.Call(context.Background(), json.RawMessage(`{"id":"missing"}`))
	if err == nil || !strings.Contains(err.Error(), "unknown id") {
		t.Fatalf("Call() error = %v, want unknown id error", err)
	}
}

func waitForExit(t *testing.T, tool tools.Function, id string) Result {
	t.Helper()
	raw, err := json.Marshal(map[string]string{"id": id})
	if err != nil {
		t.Fatalf("Marshal() error = %v", err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		result, err := tool.Call(context.Background(), raw)
		if err != nil {
			t.Fatalf("shell_output Call() error = %v", err)
		}
		got := result.(Result)
		if !got.Running {
			return got
		}
		if time.Now().After(deadline) {
			t.Fatalf("shell_output timed out waiting for exit: %+v", got)
		}
		time.Sleep(5 * time.Millisecond)
	}
}
