package agent

import "testing"

func TestShouldPreferOverrideOverFlagAndDefaultWhenAllSet(t *testing.T) {
	got := ResolveSelection(
		Selection{Model: "o/m", Effort: "max"},
		Selection{Model: "f/m", Effort: "low"},
		Selection{Model: "d/m", Effort: "high"},
	)

	if got.Model != "o/m" || got.Effort != "max" {
		t.Errorf("ResolveSelection = %+v, want o/m max", got)
	}
}

func TestShouldFallBackToFlagWhenOverrideEmpty(t *testing.T) {
	got := ResolveSelection(
		Selection{},
		Selection{Model: "f/m", Effort: "low"},
		Selection{Model: "d/m", Effort: "high"},
	)

	if got.Model != "f/m" || got.Effort != "low" {
		t.Errorf("ResolveSelection = %+v, want f/m low", got)
	}
}

func TestShouldFallBackToDefaultWhenOverrideAndFlagEmpty(t *testing.T) {
	got := ResolveSelection(Selection{}, Selection{}, Selection{Model: "d/m", Effort: "high"})

	if got.Model != "d/m" || got.Effort != "high" {
		t.Errorf("ResolveSelection = %+v, want d/m high", got)
	}
}

func TestShouldResolveModelAndEffortIndependently(t *testing.T) {
	got := ResolveSelection(
		Selection{Model: "o/m"},
		Selection{Effort: "low"},
		Selection{Model: "d/m", Effort: "high"},
	)

	if got.Model != "o/m" || got.Effort != "low" {
		t.Errorf("ResolveSelection = %+v, want o/m low", got)
	}
}

func TestShouldReturnEmptyWhenNothingIsSet(t *testing.T) {
	got := ResolveSelection(Selection{}, Selection{}, Selection{})

	if got.Model != "" || got.Effort != "" {
		t.Errorf("ResolveSelection = %+v, want empty", got)
	}
}

func TestShouldRecordModelAndEffortWhenSelectionStoreIsSet(t *testing.T) {
	s := &SelectionStore{}

	s.SetModel("acme/fast")
	s.SetEffort("high")

	if got := s.Override(); got.Model != "acme/fast" || got.Effort != "high" {
		t.Errorf("Override() = %+v, want acme/fast high", got)
	}
}

func TestShouldDropBothChoicesWhenSelectionStoreIsCleared(t *testing.T) {
	s := &SelectionStore{}
	s.SetModel("acme/fast")
	s.SetEffort("high")

	s.Clear()

	if got := s.Override(); got.Model != "" || got.Effort != "" {
		t.Errorf("Override() after Clear = %+v, want empty", got)
	}
}

func TestShouldResolveOverrideOverFlagOverDefaultWhenSelectionStored(t *testing.T) {
	s := &SelectionStore{}
	s.SetModel("acme/override")
	s.SetEffort("max")

	got := ResolveSelection(s.Override(), Selection{Model: "acme/flag", Effort: "low"}, Selection{Model: "acme/default", Effort: "high"})

	if got.Model != "acme/override" || got.Effort != "max" {
		t.Errorf("ResolveSelection = %+v, want the stored override", got)
	}
}

func TestShouldIgnoreWhitespaceOnlyOverrideWhenFallingBack(t *testing.T) {
	got := ResolveSelection(Selection{Model: "   "}, Selection{Model: "f/m"}, Selection{})

	if got.Model != "   " {
		t.Errorf("ResolveSelection = %+v, want the literal override untouched (callers trim)", got)
	}
}
