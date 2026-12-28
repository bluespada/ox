package cli

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"
)

func runWith(t *testing.T, args []string) (opts Options, pos []string) {
	t.Helper()
	var got Options
	var gotArgs []string
	called := false
	cmd := New("dev", func(ctx context.Context, cmd *Command, opts Options, args []string) error {
		called = true
		got = opts
		gotArgs = args
		return nil
	})
	cmd.SetArgs(args)
	cmd.SetOut(io.Discard)
	if err := cmd.ExecuteContext(context.Background()); err != nil {
		t.Fatalf("Execute error: %v", err)
	}
	if !called {
		t.Fatalf("run was not called")
	}
	return got, gotArgs
}

func TestShouldSetAllNoFlagsWhenShortFlagsMerged(t *testing.T) {
	got, args := runWith(t, []string{"-nsStp", "hi"})

	if !got.NoSession {
		t.Errorf("NoSession = false, want true")
	}
	if !got.NoSkills {
		t.Errorf("NoSkills = false, want true")
	}
	if !got.NoTools {
		t.Errorf("NoTools = false, want true")
	}
	if got.Prompt != "hi" {
		t.Errorf("Prompt = %q, want %q", got.Prompt, "hi")
	}
	if len(args) != 0 {
		t.Errorf("positional args = %q, want none", args)
	}
}

func TestShouldParseLongFlagsWhenPassedSeparately(t *testing.T) {
	got, args := runWith(t, []string{
		"--model", "anthropic/claude", "--effort", "high", "--models", "--prompt", "hello",
	})

	if got.Model != "anthropic/claude" {
		t.Errorf("Model = %q, want %q", got.Model, "anthropic/claude")
	}
	if got.Effort != "high" {
		t.Errorf("Effort = %q, want %q", got.Effort, "high")
	}
	if !got.Models {
		t.Errorf("Models = false, want true")
	}
	if got.Prompt != "hello" {
		t.Errorf("Prompt = %q, want %q", got.Prompt, "hello")
	}
	if len(args) != 0 {
		t.Errorf("positional args = %q, want none", args)
	}
}

func TestShouldAttachShortValueWhenRestOfBundleIsValue(t *testing.T) {
	got, _ := runWith(t, []string{"-mopenai/gpt", "-elow", "-phello"})

	if got.Model != "openai/gpt" {
		t.Errorf("Model = %q, want %q", got.Model, "openai/gpt")
	}
	if got.Effort != "low" {
		t.Errorf("Effort = %q, want %q", got.Effort, "low")
	}
	if got.Prompt != "hello" {
		t.Errorf("Prompt = %q, want %q", got.Prompt, "hello")
	}
}

func TestShouldJoinPositionalArgsWhenNoPromptFlag(t *testing.T) {
	got, args := runWith(t, []string{"hello", "world"})

	if got.Prompt != "hello world" {
		t.Errorf("Prompt = %q, want %q", got.Prompt, "hello world")
	}
	if len(args) != 2 || args[0] != "hello" || args[1] != "world" {
		t.Errorf("positional args = %q, want [hello world]", args)
	}
}

func TestShouldKeepFlagLikeArgsPositionalWhenAfterDoubleDash(t *testing.T) {
	got, args := runWith(t, []string{"--", "--no-tools"})

	if got.NoTools {
		t.Errorf("NoTools = true, want false")
	}
	if len(args) != 1 || args[0] != "--no-tools" {
		t.Errorf("positional args = %q, want [--no-tools]", args)
	}
}

func TestShouldReturnErrorWhenUnknownFlag(t *testing.T) {
	cmd := New("dev", nil)
	cmd.SetArgs([]string{"--bogus"})
	var out bytes.Buffer
	cmd.SetOut(&out)

	err := cmd.ExecuteContext(context.Background())
	if err == nil {
		t.Fatalf("Execute = nil, want unknown flag error")
	}
	if err.Error() != "unknown flag: --bogus" {
		t.Errorf("error = %q, want %q", err.Error(), "unknown flag: --bogus")
	}
}

func TestShouldPrintHelpWhenHelpFlagPassed(t *testing.T) {
	cmd := New("dev", nil)
	cmd.SetArgs([]string{"-h"})
	var out bytes.Buffer
	cmd.SetOut(&out)

	if err := cmd.ExecuteContext(context.Background()); err != nil {
		t.Fatalf("Execute error: %v", err)
	}
	text := out.String()
	if !strings.Contains(text, "Usage:") {
		t.Errorf("help missing Usage section: %q", text)
	}
	if !strings.Contains(text, "-p, --prompt <value>") {
		t.Errorf("help missing prompt flag: %q", text)
	}
	if !strings.Contains(text, "-n, --no-session") {
		t.Errorf("help missing no-session flag: %q", text)
	}
}

func TestShouldUseDefaultPortWhenDebugPprofBare(t *testing.T) {
	got, _ := runWith(t, []string{"--debug-pprof"})

	if got.DebugPprof != DefaultDebugPprofPort {
		t.Errorf("DebugPprof = %d, want %d", got.DebugPprof, DefaultDebugPprofPort)
	}
}

func TestShouldUseGivenPortWhenDebugPprofHasValue(t *testing.T) {
	got, _ := runWith(t, []string{"--debug-pprof=9090"})

	if got.DebugPprof != 9090 {
		t.Errorf("DebugPprof = %d, want 9090", got.DebugPprof)
	}
}

func TestShouldLeaveDebugPprofOffWhenFlagAbsent(t *testing.T) {
	got, _ := runWith(t, []string{"hi"})

	if got.DebugPprof != 0 {
		t.Errorf("DebugPprof = %d, want 0", got.DebugPprof)
	}
}

func TestShouldRequireSessionIDAfterResume(t *testing.T) {
	cmd := New("dev", nil)
	cmd.SetArgs([]string{"--resume"})
	cmd.SetOut(io.Discard)
	if err := cmd.ExecuteContext(context.Background()); err == nil {
		t.Error("Execute error = nil, want missing value error")
	}
}

func TestShouldResumeGivenSessionID(t *testing.T) {
	for _, argv := range [][]string{
		{"--resume", "01a2bb1e-28bf-7e66-a0d9-a356ecfb101f"},
		{"--resume=01a2bb1e-28bf-7e66-a0d9-a356ecfb101f"},
	} {
		got, args := runWith(t, argv)
		if got.ResumeID != "01a2bb1e-28bf-7e66-a0d9-a356ecfb101f" {
			t.Errorf("%q: ResumeID=%q, want the session ID", argv, got.ResumeID)
		}
		if len(args) != 0 {
			t.Errorf("%q: args = %q, want none", argv, args)
		}
	}
}

func TestShouldRejectInvalidDebugPprofPort(t *testing.T) {
	cmd := New("dev", nil)
	cmd.SetArgs([]string{"--debug-pprof=70000"})
	cmd.SetOut(io.Discard)
	if err := cmd.ExecuteContext(context.Background()); err == nil {
		t.Error("Execute error = nil, want invalid port error")
	}
}
