package transcript

import (
	"testing"

	"github.com/bluespada/ox/internal/tui/state"
)

func TestShouldSkipPlaceholderForEmptyPendingAssistant(t *testing.T) {
	if !pendingPlaceholder(state.Entry{Role: state.RoleAssistant, Pending: true}) {
		t.Fatal("pending assistant with no text = false, want true")
	}
}

func TestShouldKeepPendingAssistantWithTextVisible(t *testing.T) {
	if pendingPlaceholder(state.Entry{Role: state.RoleAssistant, Pending: true, Text: "hi"}) {
		t.Fatal("pending assistant with text = true, want false")
	}
}

func TestShouldKeepPendingAssistantWithErrorVisible(t *testing.T) {
	if pendingPlaceholder(state.Entry{Role: state.RoleAssistant, Pending: true, Error: "boom"}) {
		t.Fatal("pending assistant with error = true, want false")
	}
}

func TestShouldKeepSettledEmptyAssistantVisible(t *testing.T) {
	if pendingPlaceholder(state.Entry{Role: state.RoleAssistant}) {
		t.Fatal("settled assistant = true, want false")
	}
}

func TestShouldAnimatePendingAssistantWhileTurnRuns(t *testing.T) {
	if !rowAnimates(state.Entry{Role: state.RoleAssistant, Pending: true, Text: "x"}, true) {
		t.Fatal("pending assistant while busy = false, want true")
	}
}

func TestShouldNotCachePendingAssistantWhenTurnIsIdle(t *testing.T) {
	if !rowAnimates(state.Entry{Role: state.RoleAssistant, Pending: true, Text: "x"}, false) {
		t.Fatal("pending assistant while idle = false, want true: its markdown may still publish")
	}
}

func TestShouldAlwaysRebuildAssistantMarkdownRow(t *testing.T) {
	if !rowAnimates(state.Entry{Role: state.RoleAssistant, Text: "answer"}, false) {
		t.Fatal("assistant markdown row = false, want true: the kit publishes its snapshot off-frame")
	}
}

func TestShouldAlwaysRebuildCompactMarkdownRow(t *testing.T) {
	if !rowAnimates(state.Entry{Role: state.RoleCompact, Text: "summary"}, false) {
		t.Fatal("compact markdown row = false, want true")
	}
}

func TestShouldCacheSettledUserRow(t *testing.T) {
	if rowAnimates(state.Entry{Role: state.RoleUser, Text: "question"}, true) {
		t.Fatal("user row = true, want false")
	}
}

func TestShouldCacheSettledToolRow(t *testing.T) {
	if rowAnimates(state.Entry{Role: state.RoleTool, Name: "Bash", Result: "ok"}, true) {
		t.Fatal("settled tool row = true, want false")
	}
}

func TestShouldAnimatePendingToolWhileTurnRuns(t *testing.T) {
	if !rowAnimates(state.Entry{Role: state.RoleTool, Pending: true}, true) {
		t.Fatal("pending tool while busy = false, want true")
	}
}
