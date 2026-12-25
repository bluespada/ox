package loading

import (
	"strings"
	"testing"
	"time"

	"github.com/bluespada/ranch/pkg/rentest"

	"github.com/bluespada/ox/internal/tui/state"
)

func renderLoading(t *testing.T, st state.State) *rentest.Handle {
	t.Helper()
	return renderLoadingAt(t, st, 80)
}

func renderLoadingAt(t *testing.T, st state.State, width int) *rentest.Handle {
	t.Helper()
	comp := &Component{Store: state.New(st)}
	h := rentest.Render(t, comp, rentest.Size{Width: width, Height: 6})
	t.Cleanup(h.Close)
	return h
}

func TestShouldDrawStatusWithPhaseTokensAndElapsed(t *testing.T) {
	h := renderLoading(t, state.State{Status: state.Status{
		Busy:       true,
		TurnInput:  1200,
		TurnOutput: 340,
		TurnStart:  time.Now().Add(-5 * time.Second),
	}})
	text := h.Text()
	for _, want := range []string{"Working", "↓ 1.2K", "↑ 340", "5s"} {
		if !strings.Contains(text, want) {
			t.Fatalf("screen = %q, want %q", text, want)
		}
	}
}

func TestShouldNameRunningToolAndHideZeroTokens(t *testing.T) {
	h := renderLoading(t, state.State{Status: state.Status{
		Busy:      true,
		Activity:  "shell",
		TurnStart: time.Now(),
	}})
	text := h.Text()
	for _, want := range []string{"Shell"} {
		if !strings.Contains(text, want) {
			t.Fatalf("screen = %q, want %q", text, want)
		}
	}
	for _, unwanted := range []string{"Thinking", "Running", "↓", "↑"} {
		if strings.Contains(text, unwanted) {
			t.Fatalf("screen = %q, want no %q", text, unwanted)
		}
	}
}

func TestShouldNameCompactingPhase(t *testing.T) {
	h := renderLoading(t, state.State{Status: state.Status{Compacting: true}})
	if !strings.Contains(h.Text(), "Compacting") {
		t.Fatalf("screen = %q, want Compacting", h.Text())
	}
}

func TestShouldEllipsizeLongStatusOnOneRow(t *testing.T) {
	h := renderLoadingAt(t, state.State{Status: state.Status{
		Busy:     true,
		Activity: "a very long running tool name that will not fit on the row",
	}}, 30)
	lines := strings.Split(strings.TrimRight(h.Text(), "\n"), "\n")
	row := ""
	for _, line := range lines {
		if strings.Contains(line, "…") {
			row = line
		}
	}
	if row == "" {
		t.Fatalf("screen = %q, want an ellipsized status on one row", h.Text())
	}
	if strings.Contains(row, "a very long running tool name that will not fit") {
		t.Fatalf("row = %q, want the status clipped", row)
	}
	if !strings.Contains(row, "A very long") {
		t.Fatalf("row = %q, want the capitalized status text to lead the row", row)
	}
}
func TestShouldShowThinkingWhileReasoning(t *testing.T) {
	h := renderLoading(t, state.State{Status: state.Status{
		Busy:      true,
		Reasoning: true,
		TurnStart: time.Now(),
	}})
	if !strings.Contains(h.Text(), "Thinking") || strings.Contains(h.Text(), "Working") {
		t.Fatalf("screen = %q, want Thinking while reasoning", h.Text())
	}
}
