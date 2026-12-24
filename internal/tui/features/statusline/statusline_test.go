package statusline

import (
	"strings"
	"testing"

	"github.com/bluespada/ranch/pkg/rentest"

	"github.com/bluespada/ox/internal/schema/transport"
	"github.com/bluespada/ox/internal/tui/state"
)

func renderStatus(t *testing.T, st state.State) *rentest.Handle {
	t.Helper()
	store := state.New(st)
	comp := &Component{Store: store, CWD: "/work/ox"}
	h := rentest.Render(t, comp, rentest.Size{Width: 100, Height: 20})
	t.Cleanup(h.Close)
	return h
}

func TestShouldDrawWorkspaceModelAndUsageFigures(t *testing.T) {
	h := renderStatus(t, state.State{Status: state.Status{
		Model:         "test/m",
		Effort:        "high",
		ContextUsed:   12300,
		ContextWindow: 200000,
		Usage:         &transport.Usage{Cost: &transport.Cost{Total: 12.4}},
		LastUsage:     &transport.Usage{Input: 1, CacheRead: 99, CacheWrite: 0},
	}})
	text := h.Text()
	for _, want := range []string{"/work/ox", "test/m", "high", "? shortcuts", "12.3K/200K (6%)", "CH 99%", "$12"} {
		if !strings.Contains(text, want) {
			t.Fatalf("screen = %q, want %q", text, want)
		}
	}
}

func TestShouldShowDashBeforeFirstUsage(t *testing.T) {
	h := renderStatus(t, state.State{Status: state.Status{ContextWindow: 1_000_000}})
	if !strings.Contains(h.Text(), "--/1M") {
		t.Fatalf("screen = %q, want --/1M before usage", h.Text())
	}
}

func TestShouldHideFiguresWhenZero(t *testing.T) {
	h := renderStatus(t, state.State{Status: state.Status{Model: "test/m"}})
	text := h.Text()
	for _, unwanted := range []string{"CH", "$", "/200K"} {
		if strings.Contains(text, unwanted) {
			t.Fatalf("screen = %q, want %q hidden while its value is zero", text, unwanted)
		}
	}
}

func TestShouldAbbreviateHomeInWorkspace(t *testing.T) {
	store := state.New(state.State{})
	comp := &Component{Store: store, CWD: "/home/me/Apps/ox", Home: "/home/me"}
	h := rentest.Render(t, comp, rentest.Size{Width: 100, Height: 20})
	defer h.Close()
	if !strings.Contains(h.Text(), "~/Apps/ox") {
		t.Fatalf("screen = %q, want ~/Apps/ox", h.Text())
	}
}

func TestShouldHideHintWhileShortcutsOpen(t *testing.T) {
	h := renderStatus(t, state.State{Shortcuts: true})
	text := h.Text()
	for _, want := range []string{"enter", "send the prompt", "ctrl+c", "clear the draft"} {
		if !strings.Contains(text, want) {
			t.Fatalf("screen = %q, want %q in the bindings panel", text, want)
		}
	}
	if strings.Contains(text, "? shortcuts") {
		t.Fatalf("screen = %q, want the hint hidden while the panel is open", text)
	}
}
