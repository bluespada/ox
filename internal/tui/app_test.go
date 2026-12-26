package tui

import (
	"testing"

	"github.com/bluespada/ranch"
	"github.com/bluespada/ranch/pkg/rentest"

	"github.com/bluespada/ox/internal/tui/state"
)

func TestShouldRenderShellAndAppendSubmittedPrompt(t *testing.T) {
	previous := state.UI.Get()
	t.Cleanup(func() { state.UI.Set(previous) })
	state.UI.Set(state.UIState{CWD: "/work", Model: "openai/gpt", Effort: "high"})

	screen := NewTUI(Options{})
	h := rentest.Render(t, screen, rentest.Size{Width: 80, Height: 24})
	defer h.Close()

	if !h.WaitText("Message ox") || !h.WaitText("openai/gpt") {
		t.Fatalf("screen = %q, want composer and status line", h.Text())
	}
	h.Type("hello")
	h.Key(ranch.KeyEnter)
	if !h.WaitText("> hello") {
		t.Fatalf("screen = %q, want submitted user row", h.Text())
	}
}
