package tui

import (
	"testing"

	"github.com/bluespada/ranch"
	"github.com/bluespada/ranch/pkg/rentest"

	"github.com/bluespada/ox/internal/tui/state"
)

func TestShouldToggleToolAndReasoningViewOnCtrlOAndCtrlT(t *testing.T) {
	previous := state.View.Get()
	t.Cleanup(func() { state.View.Set(previous) })
	app := NewTUI(Options{})
	if !app.handleCompletionKey(ranch.Key{Code: ranch.KeyO, Mods: ranch.ModCtrl}) {
		t.Fatal("Ctrl+O = unhandled, want the tool view toggled")
	}
	if !state.View.Get().ToolsExpanded {
		t.Fatal("ToolsExpanded = false, want true after Ctrl+O")
	}
	if !app.handleCompletionKey(ranch.Key{Code: ranch.KeyT, Mods: ranch.ModCtrl}) {
		t.Fatal("Ctrl+T = unhandled, want the reasoning view toggled")
	}
	if !state.View.Get().ShowReasoning {
		t.Fatal("ShowReasoning = false, want true after Ctrl+T")
	}
}

func TestShouldToggleViewOnCtrlOAndCtrlTKeys(t *testing.T) {
	previous := state.View.Get()
	t.Cleanup(func() { state.View.Set(previous) })
	screen := NewTUI(Options{})
	h := rentest.Render(t, screen, rentest.Size{Width: 80, Height: 24})
	defer h.Close()

	h.Press(ranch.Key{Code: ranch.KeyO, Mods: ranch.ModCtrl})
	if !h.WaitFor(func() bool { return state.View.Get().ToolsExpanded }) {
		t.Fatal("ToolsExpanded = false, want true after the Ctrl+O key")
	}
	h.Press(ranch.Key{Code: ranch.KeyT, Mods: ranch.ModCtrl})
	if !h.WaitFor(func() bool { return state.View.Get().ShowReasoning }) {
		t.Fatal("ShowReasoning = false, want true after the Ctrl+T key")
	}
}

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
	if !h.WaitText("┃ hello") {
		t.Fatalf("screen = %q, want submitted user row", h.Text())
	}
}
