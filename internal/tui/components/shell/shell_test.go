package shell

import (
	"testing"

	"github.com/bluespada/ranch"
	"github.com/bluespada/ranch/pkg/rentest"

	"github.com/bluespada/ox/internal/tui/components/composer"
	"github.com/bluespada/ox/internal/tui/components/threads"
	tuistate "github.com/bluespada/ox/internal/tui/state"
)

func TestShouldComposeThreadsAndComposerAndSubmitDraft(t *testing.T) {
	previous := tuistate.UI.Get()
	t.Cleanup(func() { tuistate.UI.Set(previous) })
	tuistate.UI.Set(tuistate.UIState{Session: "s1", CWD: "/work", Model: "openai/gpt", Effort: "high"})

	pane := threads.New(
		threads.Item{Kind: threads.KindUser, Text: "hi"},
		threads.Item{Kind: threads.KindAssistant, Text: "## response"},
		threads.Item{Kind: threads.KindTool, Name: "read", Text: "main.go"},
	)
	comp := composer.New()
	var submitted string
	comp.OnSubmit = func(text string) { submitted = text }
	h := rentest.Render(t, New(pane, comp), rentest.Size{Width: 80, Height: 24})
	defer h.Close()

	if !h.WaitText("hi") || !h.WaitText("read main.go") || !h.WaitText("response") {
		t.Fatalf("screen = %q, want user, tool, and assistant rows", h.Text())
	}
	if !h.WaitText("Message ox") {
		t.Fatalf("screen = %q, want input placeholder", h.Text())
	}
	if !h.WaitText("openai/gpt") || !h.WaitText("/work") || !h.WaitText("s1") {
		t.Fatalf("screen = %q, want app.UI status line", h.Text())
	}
	h.Type("hello")
	h.Key(ranch.KeyEnter)
	if submitted != "hello" {
		t.Errorf("submitted = %q, want %q", submitted, "hello")
	}
}
