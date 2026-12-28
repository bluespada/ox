package indicators

import (
	"strings"
	"testing"
	"time"

	"github.com/bluespada/ranch"
	"github.com/bluespada/ranch/pkg/rentest"

	tuistate "github.com/bluespada/ox/internal/tui/state"
)

func resetIndicator(t *testing.T) {
	t.Helper()
	previous := tuistate.Indicator.Get()
	t.Cleanup(func() { tuistate.Indicator.Set(previous) })
	tuistate.Indicator.Set(tuistate.IndicatorState{})
}

func TestShouldRestoreActiveIndicatorWhenRestoreCalled(t *testing.T) {
	resetIndicator(t)

	Restore("reasoning", 1200, 340, 1700000000000)

	want := tuistate.IndicatorState{
		Active:    true,
		Status:    "reasoning",
		Input:     1200,
		Output:    340,
		StartedMs: 1700000000000,
	}
	if got := tuistate.Indicator.Get(); got != want {
		t.Fatalf("indicator = %+v, want %+v", got, want)
	}
}

func TestShouldDefaultStatusToWorkingWhenRestoreHasNoStatus(t *testing.T) {
	resetIndicator(t)

	Restore("", 0, 0, 1700000000000)

	if got := tuistate.Indicator.Get().Status; got != tuistate.StatusWorking {
		t.Fatalf("status = %q, want %q", got, tuistate.StatusWorking)
	}
}

func TestShouldCapitalizeTheFirstRuneOnly(t *testing.T) {
	cases := map[string]string{
		"working":   "Working",
		"reasoning": "Reasoning",
		"read file": "Read file",
		"":          "",
		"årstider":  "Årstider",
	}
	for input, want := range cases {
		if got := Capitalize(input); got != want {
			t.Fatalf("Capitalize(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestShouldFormatTokensAndElapsedCompactly(t *testing.T) {
	if got := compact(340); got != "340" {
		t.Fatalf("compact(340) = %q, want 340", got)
	}
	if got := compact(1200); got != "1.2k" {
		t.Fatalf("compact(1200) = %q, want 1.2k", got)
	}
	if got := compact(2_000_000); got != "2M" {
		t.Fatalf("compact(2000000) = %q, want 2M", got)
	}
	if got := elapsedLabel(12 * time.Second); got != "12s" {
		t.Fatalf("elapsedLabel(12s) = %q, want 12s", got)
	}
	if got := elapsedLabel(65 * time.Second); got != "1m05s" {
		t.Fatalf("elapsedLabel(65s) = %q, want 1m05s", got)
	}
}

func TestShouldRenderSpinnerStatusTokensAndElapsed(t *testing.T) {
	resetIndicator(t)
	previousNow := now
	base := time.Unix(1000, 0)
	now = func() time.Time { return base }
	t.Cleanup(func() { now = previousNow })
	Start()
	SetStatus("read file")
	SetUsage(1200, 340)
	now = func() time.Time { return base.Add(5 * time.Second) }
	Tick()

	h := rentest.Render(t, New(), rentest.Size{Width: 60, Height: 1})
	defer h.Close()
	for _, want := range []string{"Read file", "↑1.2k", "↓340", "5s"} {
		if !h.WaitText(want) {
			t.Fatalf("screen = %q, want %q", h.Text(), want)
		}
	}
	if !h.WaitText("Read file (↑1.2k ↓340 5s)") {
		t.Fatalf("screen = %q, want spinner, status, and counters kept adjacent", h.Text())
	}
}

func TestShouldOnlyAdvanceElapsedWhenTheTickerTicks(t *testing.T) {
	resetIndicator(t)
	previousNow := now
	base := time.Unix(1000, 0)
	now = func() time.Time { return base }
	t.Cleanup(func() { now = previousNow })
	Start()
	now = func() time.Time { return base.Add(3 * time.Second) }
	Tick()
	if got := tuistate.Indicator.Get().ElapsedMs; got != 3_000 {
		t.Fatalf("ElapsedMs after tick = %d, want 3000", got)
	}
	now = func() time.Time { return base.Add(90 * time.Second) }
	if got := tuistate.Indicator.Get().ElapsedMs; got != 3_000 {
		t.Fatalf("ElapsedMs without tick = %d, want 3000", got)
	}
}

func TestShouldResetUsageWhenATurnStartsAgain(t *testing.T) {
	resetIndicator(t)
	Start()
	SetUsage(1200, 340)
	Start()
	if state := tuistate.Indicator.Get(); state.Input != 0 || state.Output != 0 {
		t.Fatalf("state after the second turn start = %+v, want usage reset to 0", state)
	}
}

func TestShouldIgnoreStatusAndUsageWhileIdle(t *testing.T) {
	resetIndicator(t)
	SetStatus("reasoning")
	SetUsage(10, 20)
	if state := tuistate.Indicator.Get(); state.Active || state.Status != "" || state.Input != 0 || state.Output != 0 {
		t.Fatalf("state after idle updates = %+v, want the zero state", state)
	}
}

func TestShouldHideTheIndicatorWhileNoTurnRuns(t *testing.T) {
	resetIndicator(t)
	h := rentest.Render(t, indicatorHost{indicator: New()}, rentest.Size{Width: 60, Height: 1})
	defer h.Close()
	if !h.WaitText("idle") || strings.Contains(h.Text(), "Working") {
		t.Fatalf("screen = %q, want no indicator while idle", h.Text())
	}
}

type indicatorHost struct {
	indicator *Component
}

func (h indicatorHost) Render() ranch.Element {
	if el := h.indicator.Render(); el != nil {
		return el
	}
	return ranch.Text{Child: "idle"}
}
