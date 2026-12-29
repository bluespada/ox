package app

import (
	"context"
	"errors"
	"testing"

	"github.com/bluespada/ox/internal/core/agent"
	"github.com/bluespada/ox/internal/core/sessions"
	"github.com/bluespada/ox/internal/protocol"
)

// The summarizer runs one child agent turn via a spawned ephemeral child: it
// forwards the summary system prompt and the summarization prompt to a
// helper runner and returns the child's final text.

type summaryRunnerFake struct {
	system string
	prompt string
	text   string
	usage  *protocol.Usage
	err    error
	calls  int
}

func (f *summaryRunnerFake) run(_ context.Context, system, prompt string) (string, *protocol.Usage, error) {
	f.calls++
	f.system = system
	f.prompt = prompt
	return f.text, f.usage, f.err
}

func TestSummarizerShouldForwardSystemAndPromptAndReturnTheChildText(t *testing.T) {
	runner := &summaryRunnerFake{text: "## Goal\nkeep it", usage: &protocol.Usage{Input: 10, Output: 4}}
	sum := newRunnerSummarizer(runner.run)

	text, usage, err := sum.Summarize(context.Background(), "system-prompt", "the conversation")

	if err != nil {
		t.Fatalf("Summarize() error = %v", err)
	}
	if runner.system != "system-prompt" || runner.prompt != "the conversation" {
		t.Fatalf("runner saw system=%q prompt=%q, want system-prompt / the conversation", runner.system, runner.prompt)
	}
	if text != "## Goal\nkeep it" {
		t.Fatalf("Summarize() text = %q, want the runner text", text)
	}
	if usage == nil || usage.Input != 10 || usage.Output != 4 {
		t.Fatalf("Summarize() usage = %+v, want input 10 output 4", usage)
	}
}

func TestSummarizerShouldReturnTheRunnerError(t *testing.T) {
	runner := &summaryRunnerFake{err: errors.New("provider down")}
	sum := newRunnerSummarizer(runner.run)

	_, _, err := sum.Summarize(context.Background(), "s", "p")

	if err == nil || err.Error() != "provider down" {
		t.Fatalf("Summarize() error = %v, want provider down", err)
	}
}

func TestSpawnSummarizerShouldSpawnAnEphemeralChildAndUseItsSession(t *testing.T) {
	pool, _ := newSpawnTestPool(t)
	ctx := context.Background()
	parent, err := pool.NewAgent(ctx, "", "", t.TempDir(), false, false)
	if err != nil {
		t.Fatalf("NewAgent(parent) error = %v", err)
	}
	var seenParent, seenSystem, seenPrompt string
	pool.summarizeFunc = func(_ context.Context, parentID, system, prompt string) (string, *protocol.Usage, error) {
		seenParent, seenSystem, seenPrompt = parentID, system, prompt
		return "summary text", nil, nil
	}

	sum, err := newSpawnSummarizer(pool, parent.SessionID, agent.CompactionConfig{})
	if err != nil {
		t.Fatalf("newSpawnSummarizer() error = %v", err)
	}
	var _ sessions.Summarizer = sum
	text, _, err := sum.Summarize(ctx, "summary system", "summarize this")
	if err != nil {
		t.Fatalf("Summarize() error = %v", err)
	}
	if text != "summary text" {
		t.Fatalf("Summarize() text = %q, want summary text", text)
	}
	if seenParent != parent.SessionID || seenSystem != "summary system" || seenPrompt != "summarize this" {
		t.Fatalf("summarize saw parent=%q system=%q prompt=%q, want %q summary system summarize this", seenParent, seenSystem, seenPrompt, parent.SessionID)
	}
}
