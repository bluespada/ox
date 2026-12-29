package shell

import (
	"sync/atomic"
	"testing"

	"github.com/bluespada/ranch"
	"github.com/bluespada/ranch/pkg/rentest"

	"github.com/bluespada/ox/internal/protocol"
	"github.com/bluespada/ox/internal/tui/components/composer"
	"github.com/bluespada/ox/internal/tui/components/indicators"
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
		threads.Item{Kind: threads.KindTool, Name: "read", Args: "main.go"},
	)
	comp := composer.New()
	var submitted string
	comp.OnSubmit = func(text string) { submitted = text }
	h := rentest.Render(t, New(pane, comp), rentest.Size{Width: 80, Height: 24})
	defer h.Close()

	if !h.WaitText("hi") || !h.WaitText("Ran Read") || !h.WaitText("response") {
		t.Fatalf("screen = %q, want user, tool, and assistant rows", h.Text())
	}
	if !h.WaitText("Message ox") {
		t.Fatalf("screen = %q, want input placeholder", h.Text())
	}
	if !h.WaitText("openai/gpt") || !h.WaitText("/work") || !h.WaitText("high") {
		t.Fatalf("screen = %q, want app.UI status line", h.Text())
	}
	h.Type("hello")
	h.Key(ranch.KeyEnter)
	if submitted != "hello" {
		t.Errorf("submitted = %q, want %q", submitted, "hello")
	}
}

type countingShell struct {
	shell   *Shell
	renders atomic.Int64
}

func (c *countingShell) Render() ranch.Element {
	c.renders.Add(1)
	return c.shell.Render()
}

func TestShouldLeaveShellUntouchedWhenIndicatorStateChanges(t *testing.T) {
	previous := tuistate.Indicator.Get()
	t.Cleanup(func() { tuistate.Indicator.Set(previous) })
	tuistate.Indicator.Set(tuistate.IndicatorState{})

	host := &countingShell{shell: New(threads.New(), composer.New())}
	h := rentest.Render(t, host, rentest.Size{Width: 80, Height: 24})
	defer h.Close()

	indicators.Start()
	if !h.WaitText("Working") {
		t.Fatalf("screen = %q, want the active indicator", h.Text())
	}
	before := host.renders.Load()

	indicators.SetStatus("read file")
	tuistate.SetUsage(protocol.UsageState{Turn: protocol.Usage{Input: 1200, Output: 340}})
	tuistate.Indicator.Update(func(s *tuistate.IndicatorState) { s.ElapsedMs = 5000 })
	if !h.WaitText("Read file (↑1.2k ↓340 5s)") {
		t.Fatalf("screen = %q, want the updated indicator row", h.Text())
	}
	if got := host.renders.Load(); got != before {
		t.Fatalf("shell renders = %d, want %d: indicator updates must not rebuild the shell", got, before)
	}

	indicators.Stop()
	if !h.WaitFor(func() bool { return host.renders.Load() > before }) {
		t.Fatal("shell renders did not grow after the indicator stopped: Active must still dirty the shell")
	}
}

func TestShouldLeaveShellUntouchedWhenTranscriptDeltaStreams(t *testing.T) {
	pane := threads.New(threads.Item{Kind: threads.KindUser, Text: "stored"})
	host := &countingShell{shell: New(pane, composer.New())}
	h := rentest.Render(t, host, rentest.Size{Width: 80, Height: 24})
	defer h.Close()

	if !h.WaitText("stored") {
		t.Fatalf("screen = %q, want the frozen row", h.Text())
	}
	before := host.renders.Load()

	pane.StartTurn("prompt")
	pane.AppendText("answer")
	if !h.WaitText("answer") {
		t.Fatalf("screen = %q, want the delta row", h.Text())
	}
	if got := host.renders.Load(); got != before {
		t.Fatalf("shell renders = %d, want %d: transcript deltas must not rebuild the shell", got, before)
	}
}
