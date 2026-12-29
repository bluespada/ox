package sessions

import (
	"context"
	"strings"
	"testing"

	"github.com/bluespada/ox/internal/protocol"
)

type promptCaptureSummarizer struct {
	systems []string
	prompts []string
}

func (s *promptCaptureSummarizer) Summarize(_ context.Context, system, prompt string) (string, *protocol.Usage, error) {
	s.systems = append(s.systems, system)
	s.prompts = append(s.prompts, prompt)
	return "summary", nil, nil
}

func TestCompactShouldAppendCustomInstructionsToTheSummaryPrompt(t *testing.T) {
	store := storeWithMessages(t,
		compactionMessage(protocol.RoleUser, longText(400)),
		compactionMessage(protocol.RoleAssistant, longText(400)),
		compactionMessage(protocol.RoleUser, "tail"),
	)
	capture := &promptCaptureSummarizer{}

	_, err := store.CompactWith(context.Background(), 1, "focus on the auth refactor", capture)
	if err != nil {
		t.Fatalf("CompactWith() error = %v", err)
	}

	if len(capture.prompts) == 0 || !strings.Contains(capture.prompts[0], "Additional focus: focus on the auth refactor") {
		t.Fatalf("prompt = %q, want the custom focus appended", capture.prompts[0])
	}
}

func TestCompactShouldNotAppendAFocusWhenNoInstructions(t *testing.T) {
	store := storeWithMessages(t,
		compactionMessage(protocol.RoleUser, longText(400)),
		compactionMessage(protocol.RoleAssistant, longText(400)),
		compactionMessage(protocol.RoleUser, "tail"),
	)
	capture := &promptCaptureSummarizer{}

	_, err := store.CompactWith(context.Background(), 1, "", capture)
	if err != nil {
		t.Fatalf("CompactWith() error = %v", err)
	}

	if strings.Contains(capture.prompts[0], "Additional focus") {
		t.Fatalf("prompt = %q, want no Additional focus when instructions are empty", capture.prompts[0])
	}
}
