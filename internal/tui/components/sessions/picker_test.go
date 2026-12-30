package sessions

import (
	"strings"
	"testing"

	"github.com/bluespada/ranch/pkg/rentest"

	"github.com/bluespada/ox/internal/protocol"
	tuistate "github.com/bluespada/ox/internal/tui/state"
)

func withStore(t *testing.T, state tuistate.SessionsState) {
	t.Helper()
	previous := tuistate.Sessions.Get()
	t.Cleanup(func() { tuistate.Sessions.Set(previous) })
	tuistate.Sessions.Set(state)
}

func TestShouldRenderSessionsWithTitleModelEffortAndAge(t *testing.T) {
	withStore(t, tuistate.SessionsState{Open: true, Items: []protocol.SessionSummary{
		{ID: "a", Title: "fix the parser", Model: "anthropic/claude", Effort: "high", Age: "2h"},
		{ID: "b", Title: "write docs", Model: "openai/gpt", Effort: "low", Age: "3d"},
	}})
	picker := New()
	h := rentest.Render(t, picker, rentest.Size{Width: 70, Height: 10})
	defer h.Close()

	if !h.WaitText("This folder") || !h.WaitText("All workspaces") {
		t.Fatalf("screen = %q, want the scope tabs", h.Text())
	}
	if strings.Contains(h.Text(), "Sessions") {
		t.Fatalf("screen = %q, want no title or count line", h.Text())
	}
	if !h.WaitText("fix the parser") || !h.WaitText("anthropic/claude") || !h.WaitText("high") || !h.WaitText("2h") {
		t.Fatalf("screen = %q, want the first row columns", h.Text())
	}
	lines := h.Lines()
	var first string
	for _, line := range lines {
		if strings.Contains(line, "fix the parser") {
			first = line
			break
		}
	}
	if !strings.Contains(first, "› fix the parser") {
		t.Fatalf("row = %q, want the selection marker on the first row", first)
	}
}

func TestShouldFallBackToPreviewWhenTitleIsEmpty(t *testing.T) {
	withStore(t, tuistate.SessionsState{Open: true, Items: []protocol.SessionSummary{
		{ID: "a", Preview: "  hello there\nsecond line", Model: "", Effort: "", Age: "now"},
	}})
	h := rentest.Render(t, New(), rentest.Size{Width: 60, Height: 8})
	defer h.Close()

	if !h.WaitText("hello there") {
		t.Fatalf("screen = %q, want the preview as the row title", h.Text())
	}
	if !h.WaitText("—") {
		t.Fatalf("screen = %q, want a placeholder for the empty model and effort", h.Text())
	}
}

func TestShouldShowEmptyStateWhenNoSessionsMatch(t *testing.T) {
	withStore(t, tuistate.SessionsState{Open: true, Tab: TabThisFolder})
	h := rentest.Render(t, New(), rentest.Size{Width: 60, Height: 8})
	defer h.Close()
	if !h.WaitText("No sessions in this folder") {
		t.Fatalf("screen = %q, want the folder empty state", h.Text())
	}

	tuistate.Sessions.Update(func(s *tuistate.SessionsState) { s.Tab = TabAll })
	if !h.WaitText("No sessions found") {
		t.Fatalf("screen = %q, want the all-sessions empty state", h.Text())
	}
}

func TestShouldHideWhenClosed(t *testing.T) {
	withStore(t, tuistate.SessionsState{Open: false})
	if New().Render() != nil {
		t.Fatal("Render() = non-nil, want nil while the picker is closed")
	}
}
