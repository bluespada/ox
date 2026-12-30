package indicators

import (
	"testing"

	"github.com/bluespada/ox/internal/protocol"
	tuistate "github.com/bluespada/ox/internal/tui/state"
)

func TestShouldRestoreCompactionIndicatorFromTheSnapshot(t *testing.T) {
	resetIndicator(t)

	RestoreCompaction(tuistate.CompactionThreshold, 1700000000000)

	want := tuistate.IndicatorState{
		Active:    true,
		Kind:      tuistate.IndicatorCompaction,
		Status:    "auto-compacting",
		StartedMs: 1700000000000,
	}
	if got := tuistate.Indicator.Get(); got != want {
		t.Fatalf("indicator = %+v, want %+v", got, want)
	}
}

func TestShouldLabelAManualCompactionFromTheSnapshot(t *testing.T) {
	resetIndicator(t)

	RestoreCompaction(tuistate.CompactionManual, 1700000000000)

	if got := tuistate.Indicator.Get().Status; got != tuistate.StatusCompacting {
		t.Fatalf("status = %q, want %q", got, tuistate.StatusCompacting)
	}
}

func TestShouldClearTheIndicatorWhenStopCompactionOwnsIt(t *testing.T) {
	resetIndicator(t)
	StartCompaction(tuistate.CompactionManual)

	StopCompaction()

	if got := tuistate.Indicator.Get(); got != (tuistate.IndicatorState{}) {
		t.Fatalf("indicator = %+v, want the zero state after a compaction stop", got)
	}
}

func TestShouldKeepTheTurnIndicatorWhenStopCompactionRuns(t *testing.T) {
	resetIndicator(t)
	Start()
	SetStatus("read file")

	StopCompaction()

	got := tuistate.Indicator.Get()
	if !got.Active || got.Kind != tuistate.IndicatorTurn || got.Status != "read file" {
		t.Fatalf("indicator = %+v, want the running turn untouched", got)
	}
}

func TestShouldKeepTheTurnUsageWhenStopCompactionRuns(t *testing.T) {
	resetIndicator(t)
	Start()
	tuistate.SetUsage(protocol.UsageState{Turn: protocol.Usage{Input: 1200, Output: 340}})

	StopCompaction()

	if got := tuistate.Usage.Get().Turn; got.Input != 1200 || got.Output != 340 {
		t.Fatalf("turn usage = %+v, want 1200/340 kept", got)
	}
}
