package indicators

import (
	"strings"
	"testing"
	"time"

	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"
	"github.com/bluespada/ranch/pkg/rentest"

	tuistate "github.com/bluespada/ox/internal/tui/state"
)

func TestStartCompactionShouldSetCompactionKindStatusAndStartTime(t *testing.T) {
	resetIndicator(t)
	previousNow := now
	base := time.Unix(1000, 0)
	now = func() time.Time { return base }
	t.Cleanup(func() { now = previousNow })

	StartCompaction(tuistate.CompactionManual)

	want := tuistate.IndicatorState{
		Active:    true,
		Kind:      tuistate.IndicatorCompaction,
		Status:    tuistate.StatusCompacting,
		StartedMs: base.UnixMilli(),
	}
	if got := tuistate.Indicator.Get(); got != want {
		t.Fatalf("indicator = %+v, want %+v", got, want)
	}
}

func TestShouldRenderCompactionIndicatorWithoutTokens(t *testing.T) {
	resetIndicator(t)
	previousNow := now
	base := time.Unix(1000, 0)
	now = func() time.Time { return base }
	t.Cleanup(func() { now = previousNow })
	StartCompaction(tuistate.CompactionManual)
	now = func() time.Time { return base.Add(12 * time.Second) }
	Tick()

	h := rentest.Render(t, New(), rentest.Size{Width: 60, Height: 1})
	defer h.Close()

	if !h.WaitText("Compacting") {
		t.Fatalf("screen = %q, want the compaction status", h.Text())
	}
	if !h.WaitText("(12s)") {
		t.Fatalf("screen = %q, want only the elapsed time in the counters", h.Text())
	}
	if strings.Contains(h.Text(), "↑") || strings.Contains(h.Text(), "↓") {
		t.Fatalf("screen = %q, want no token counters during compaction", h.Text())
	}
}

func TestShouldColorTheCompactionSpinnerAndStatusWarning(t *testing.T) {
	resetIndicator(t)
	warning := ranch.ColorHex("FFAA00")
	accent := ranch.ColorHex("7AA2F7")
	style := spinnerStyle(uikit.Colors{Warning: warning, Accent: accent}, tuistate.IndicatorCompaction)
	if style.Bar != warning || style.Muted != warning {
		t.Fatalf("compaction spinner style = %+v, want the warning bar and label", style)
	}
	turn := spinnerStyle(uikit.Colors{Warning: warning, Accent: accent, Foreground: warning, Muted: accent}, tuistate.IndicatorTurn)
	if turn.Bar != accent {
		t.Fatalf("turn spinner bar = %v, want the accent bar", turn.Bar)
	}
}
