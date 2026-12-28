package tui

import (
	"bytes"
	"testing"

	"github.com/bluespada/ranch"
	"github.com/bluespada/ranch/pkg/rentest"

	"github.com/bluespada/ox/internal/protocol"
	"github.com/bluespada/ox/internal/tui/state"
)

func TestShouldToggleToolAndReasoningViewOnCtrlOAndCtrlT(t *testing.T) {
	previous := state.View.Get()
	t.Cleanup(func() { state.View.Set(previous) })
	app := NewTUI(&Options{})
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
	screen := NewTUI(&Options{})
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

	screen := NewTUI(&Options{})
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

func TestShouldPrintResumeHintForTheLiveSession(t *testing.T) {
	app := NewTUI(&Options{})
	app.conn.Update(func(s *state.ClientState) {
		s.Session = "0193a7b2-0000-7000-8000-000000000001"
	})
	var out bytes.Buffer
	app.printResumeHint(&out)
	want := "to resume this session:\nox --resume 0193a7b2-0000-7000-8000-000000000001\n"
	if out.String() != want {
		t.Fatalf("hint = %q, want %q", out.String(), want)
	}
}

func TestShouldNotPrintResumeHintWithoutASession(t *testing.T) {
	app := NewTUI(&Options{})
	var out bytes.Buffer
	app.printResumeHint(&out)
	if out.Len() != 0 {
		t.Fatalf("hint = %q, want none without a session", out.String())
	}
}

func TestShouldRecordSessionFromEnvelope(t *testing.T) {
	app := NewTUI(&Options{})
	ev := protocol.Envelope{Channel: protocol.ChannelAgent, Topic: protocol.TopicTextDelta, SessionID: "session-1"}
	app.handleEnvelope(&ev)
	if got := app.sessionID(); got != "session-1" {
		t.Fatalf("session = %q, want session-1", got)
	}
}
