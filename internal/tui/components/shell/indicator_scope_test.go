package shell

import (
	"strings"
	"testing"
	"time"

	"github.com/bluespada/ranch/pkg/rentest"

	"github.com/bluespada/ox/internal/tui/components/composer"
	"github.com/bluespada/ox/internal/tui/components/indicators"
	"github.com/bluespada/ox/internal/tui/components/threads"
)

// TestShouldShowTheCompactionIndicatorOnTheFrameAfterItStarts pins that the
// shell's retained indicator scope stays subscribed to the indicator store
// while it renders nothing. A short deadline is the assertion. The one-second
// elapsed ticker would otherwise hide a frozen scope.
func TestShouldShowTheCompactionIndicatorOnTheFrameAfterItStarts(t *testing.T) {
	resetShellStores(t)
	h := rentest.Render(t, New(threads.New(), composer.New()), rentest.Size{Width: 80, Height: 24})
	defer h.Close()
	if !h.WaitText("Message ox") {
		t.Fatalf("screen = %q, want the composer", h.Text())
	}

	indicators.StartCompaction("manual")
	deadline := time.Now().Add(200 * time.Millisecond)
	for time.Now().Before(deadline) {
		if strings.Contains(h.Text(), "Compacting") {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("screen = %q, want the compaction indicator immediately", h.Text())
}
