package shell

import (
	"strings"
	"testing"

	"github.com/bluespada/ranch/pkg/rentest"

	"github.com/bluespada/ox/internal/tui/components/composer"
	"github.com/bluespada/ox/internal/tui/components/indicators"
	"github.com/bluespada/ox/internal/tui/components/threads"
	tuistate "github.com/bluespada/ox/internal/tui/state"
)

func resetShellStores(t *testing.T) {
	t.Helper()
	previousQueue := tuistate.Queue.Get()
	previousIndicator := tuistate.Indicator.Get()
	t.Cleanup(func() {
		tuistate.Queue.Set(previousQueue)
		tuistate.Indicator.Set(previousIndicator)
	})
	tuistate.Queue.Set(tuistate.QueueState{})
	tuistate.Indicator.Set(tuistate.IndicatorState{})
}

func TestShouldDrawTheQueueAboveTheIndicatorWhenBothAreActive(t *testing.T) {
	resetShellStores(t)
	tuistate.Queue.Set(tuistate.QueueState{Items: []string{"queued prompt"}})
	indicators.Start()

	h := rentest.Render(t, New(threads.New(), composer.New()), rentest.Size{Width: 80, Height: 24})
	defer h.Close()

	lines := h.Lines()
	queueRow, indicatorRow := -1, -1
	for i, line := range lines {
		if strings.Contains(line, "┋ queued prompt") && queueRow < 0 {
			queueRow = i
		}
		if strings.Contains(line, "Working") && indicatorRow < 0 {
			indicatorRow = i
		}
	}
	if queueRow < 0 || indicatorRow < 0 {
		t.Fatalf("screen = %q, want both the queue and the indicator", h.Text())
	}
	if queueRow >= indicatorRow {
		t.Fatalf("queue row = %d, indicator row = %d, want the queue above the indicator", queueRow, indicatorRow)
	}
}

func TestShouldLeaveTheShellUntouchedWhenOnlyTheQueueChanges(t *testing.T) {
	resetShellStores(t)
	host := &countingShell{shell: New(threads.New(), composer.New())}
	h := rentest.Render(t, host, rentest.Size{Width: 80, Height: 24})
	defer h.Close()

	tuistate.Queue.Set(tuistate.QueueState{Items: []string{"queued prompt"}})
	if !h.WaitText("┋ queued prompt") {
		t.Fatalf("screen = %q, want the queue row", h.Text())
	}
	before := host.renders.Load()

	tuistate.Queue.Set(tuistate.QueueState{Items: []string{"queued prompt", "another"}})
	if !h.WaitText("┋ another") {
		t.Fatalf("screen = %q, want the second queue row", h.Text())
	}
	if got := host.renders.Load(); got != before {
		// The shell reads only the non-empty flag, so adding an entry with the
		// queue already visible must not rebuild the shell.
		t.Fatalf("shell renders = %d, want %d: queue content must not rebuild the shell", got, before)
	}
}
