package transcript

import (
	"strings"
	"testing"

	"github.com/bluespada/ranch/pkg/rentest"

	"github.com/bluespada/ox/internal/tui/state"
)

func TestShouldRenderCompactionHeaderWithTokenCountsWhenCompactionLands(t *testing.T) {
	store := state.New(state.State{})
	state.LoadTranscript(store, []state.Entry{
		{Role: state.RoleUser, Text: "earlier question"},
		{Role: state.RoleUser, Text: "kept question"},
		{
			Role:         state.RoleCompact,
			Text:         "## Goal\nship compaction",
			TokensBefore: 12345,
			TokensAfter:  2100,
		},
	})
	h := rentest.Render(t, New(store, nil), rentest.Size{Width: 80, Height: 20})
	t.Cleanup(h.Close)
	text := h.Text()
	if !strings.Contains(text, "[compacted] 12,345 → 2,100 tokens") {
		t.Fatalf("screen = %q, want the compact header with grouped token counts", text)
	}
	if !strings.Contains(text, "ship compaction") {
		t.Fatalf("screen = %q, want the summary body rendered", text)
	}
}

// Contract: the compact row draws above the rows it kept, matching the
// context the model carries and the order a resumed session replays.
func TestShouldRenderCompactRowAboveKeptRows(t *testing.T) {
	store := state.New(state.State{})
	state.LoadTranscript(store, []state.Entry{
		{
			Role:         state.RoleCompact,
			Text:         "summary first",
			TokensBefore: 12345,
			TokensAfter:  2100,
		},
		{Role: state.RoleUser, Text: "kept question"},
		{Role: state.RoleAssistant, Text: "kept answer"},
	})
	h := rentest.Render(t, New(store, nil), rentest.Size{Width: 80, Height: 24})
	t.Cleanup(h.Close)
	text := h.Text()
	header := strings.Index(text, "[compacted]")
	kept := strings.Index(text, "kept question")
	if header < 0 || kept < 0 {
		t.Fatalf("screen = %q, want the compact header and the kept question", text)
	}
	if header > kept {
		t.Fatalf("screen = %q, want the compact header above the kept rows", text)
	}
	if !strings.Contains(text, "summary first") || !strings.Contains(text, "kept answer") {
		t.Fatalf("screen = %q, want the summary body and the kept answer", text)
	}
}

func TestShouldLeaveNoSeparatorOnSubThousandTokenCounts(t *testing.T) {
	if got := tokenCount(999); got != "999" {
		t.Fatalf("tokenCount(999) = %q, want 999", got)
	}
	if got := tokenCount(1000); got != "1,000" {
		t.Fatalf("tokenCount(1000) = %q, want 1,000", got)
	}
	if got := tokenCount(1000000); got != "1,000,000" {
		t.Fatalf("tokenCount(1000000) = %q, want 1,000,000", got)
	}
}
