package shell

import (
	"fmt"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/bluespada/ranch"
	"github.com/bluespada/ranch/pkg/rentest"

	"github.com/bluespada/ox/internal/protocol"
	"github.com/bluespada/ox/internal/tui/components/completion"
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

	if !h.WaitText("hi") || !h.WaitText("• Read") || !h.WaitText("response") {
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

type fullscreenHost struct {
	shell *Shell
}

func (h fullscreenHost) Render() ranch.Element { return h.shell.Render() }

func TestShouldKeepTheTranscriptHeightWhenTheCompletionMenuOpens(t *testing.T) {
	resetShellStores(t)
	previous := tuistate.Completions.Get()
	t.Cleanup(func() { tuistate.Completions.Set(previous) })
	tuistate.Completions.Set(completion.State{})

	pane := threads.New(
		threads.Item{Kind: threads.KindUser, Text: "one"},
		threads.Item{Kind: threads.KindAssistant, Text: "two"},
	)
	shell := New(pane, composer.New())
	shell.Fullscreen = true
	h := rentest.Render(t, fullscreenHost{shell: shell}, rentest.Size{Width: 60, Height: 24})
	defer h.Close()
	if !h.WaitText("one") || !h.WaitText("two") {
		t.Fatalf("screen = %q, want the transcript rows", h.Text())
	}
	before := pane.Viewport()

	shell.Completions.Open(completion.Query{Sigil: completion.SigilMention, Text: "a"}, []completion.Item{
		{Value: "@a"}, {Value: "@b"}, {Value: "@c"}, {Value: "@d"}, {Value: "@e"}, {Value: "@f"},
	})
	if !h.WaitText("@f") {
		t.Fatalf("screen = %q, want the menu rows", h.Text())
	}
	if got := pane.Viewport(); got != before {
		t.Fatalf("viewport = %d, want %d: opening the menu must not resize the transcript", got, before)
	}
	if strings.Contains(h.Text(), "one") && strings.Count(h.Text(), "\n") >= 24 {
		t.Fatalf("screen = %q, want the menu over the transcript", h.Text())
	}

	shell.Completions.Set([]completion.Item{{Value: "@only"}})
	if !h.WaitText("@only") {
		t.Fatalf("screen = %q, want the replaced menu rows", h.Text())
	}
	if got := pane.Viewport(); got != before {
		t.Fatalf("viewport = %d, want %d: swapping the candidates must not resize the transcript", got, before)
	}
	if !h.WaitText("one") || !h.WaitText("two") {
		t.Fatalf("screen = %q, want the transcript still drawn under the menu", h.Text())
	}
}

func TestShouldCoverTheTranscriptWithTheMenuAndRevealItAgain(t *testing.T) {
	resetShellStores(t)
	previous := tuistate.Completions.Get()
	t.Cleanup(func() { tuistate.Completions.Set(previous) })
	tuistate.Completions.Set(completion.State{})

	lines := make([]threads.Item, 0, 12)
	for i := range 12 {
		lines = append(lines, threads.Item{Kind: threads.KindUser, Text: fmt.Sprintf("row-%02d", i)})
	}
	shell := New(threads.New(lines...), composer.New())
	shell.Fullscreen = true
	h := rentest.Render(t, fullscreenHost{shell: shell}, rentest.Size{Width: 60, Height: 24})
	defer h.Close()
	if !h.WaitText("row-11") {
		t.Fatalf("screen = %q, want the transcript", h.Text())
	}
	before := shell.Threads.Viewport()
	offset := shell.Threads.Offset()

	shell.Completions.Open(completion.Query{Sigil: completion.SigilMention}, []completion.Item{{Value: "@kept"}})
	if !h.WaitText("@kept") {
		t.Fatalf("screen = %q, want the menu", h.Text())
	}
	if got := shell.Threads.Offset(); got != offset {
		t.Fatalf("offset = %d, want %d: the menu must not scroll the transcript", got, offset)
	}

	shell.Completions.Close()
	if !h.WaitFor(func() bool { return !strings.Contains(h.Text(), "@kept") }) {
		t.Fatalf("screen = %q, want the menu gone", h.Text())
	}
	if got := shell.Threads.Viewport(); got != before {
		t.Fatalf("viewport = %d, want %d after closing the menu", got, before)
	}
	if !h.WaitText("row-11") {
		t.Fatalf("screen = %q, want the transcript tail back", h.Text())
	}
}
