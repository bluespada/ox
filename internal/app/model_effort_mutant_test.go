package app

import (
	"context"
	"strings"
	"testing"

	"github.com/bluespada/ox/internal/config"
	"github.com/bluespada/ox/internal/core/agent"
	"github.com/bluespada/ox/internal/tui/state"
)

func TestShouldRefuseModelSwitchWhenTurnBusy(t *testing.T) {
	c, store := newModelController(t)
	release := make(chan struct{})
	c.setTurn(func(_ context.Context, _ string, _ agent.Hooks) error {
		<-release
		return nil
	})
	c.submit("hello")

	c.submit("/model test/m2")
	close(release)
	waitIdle(t, c)

	if got := c.Model(); got != "test/m" {
		t.Errorf("Model() = %q, want the original test/m while busy", got)
	}
	refused := false
	for _, entry := range store.Get().Entries {
		if entry.Role == state.RoleSystem && strings.Contains(entry.Text, "cannot switch model") {
			refused = true
		}
	}
	if !refused {
		t.Fatalf("entries = %+v, want a busy refusal note", store.Get().Entries)
	}
}

func TestShouldRejectModelRefWithoutSlashWhenModelCommandRuns(t *testing.T) {
	c, _ := newModelController(t)

	c.submit("/model nope")

	if got := c.Model(); got != "test/m" {
		t.Errorf("Model() = %q, want the original test/m", got)
	}
}

func TestShouldRejectEffortWhenTurnBusy(t *testing.T) {
	c, store := newModelController(t)
	release := make(chan struct{})
	c.setTurn(func(_ context.Context, _ string, _ agent.Hooks) error {
		<-release
		return nil
	})
	c.submit("hello")

	c.submit("/effort high")
	close(release)
	waitIdle(t, c)

	if got := c.Effort(); got != "medium" {
		t.Errorf("Effort() = %q, want the configured medium while busy", got)
	}
	refused := false
	for _, entry := range store.Get().Entries {
		if entry.Role == state.RoleSystem && strings.Contains(entry.Text, "cannot change effort") {
			refused = true
		}
	}
	if !refused {
		t.Fatalf("entries = %+v, want a busy refusal note", store.Get().Entries)
	}
}

func TestShouldPreferOverrideOverFlagAndDefaultWhenBothSet(t *testing.T) {
	a := &App{opts: Options{Model: "test/m", Effort: "low"}}
	snapshot := &config.Snapshot{
		Settings: &config.Settings{DefaultModel: "test/m", DefaultEffort: "high"},
		Models: &config.Models{Providers: map[string]config.Provider{
			"test": {Models: map[string]config.Model{"m": {}, "m2": {}}},
		}},
	}
	a.snapshot = snapshot
	a.modelOverrideSet("test/m2")
	a.effortOverrideSet("max")

	if got := a.modelRef(); got != "test/m2" {
		t.Errorf("modelRef() = %q, want the override test/m2 over the flag", got)
	}
	if got := a.effort(); got != "max" {
		t.Errorf("effort() = %q, want the override max over the flag", got)
	}
}

func TestShouldFallBackToSettingsWhenNoOverrideOrFlag(t *testing.T) {
	a := &App{}
	a.snapshot = &config.Snapshot{
		Settings: &config.Settings{DefaultModel: "test/m", DefaultEffort: "high"},
	}
	if got := a.modelRef(); got != "" {
		t.Errorf("modelRef() = %q, want empty when no override or flag", got)
	}
	if got := a.effort(); got != "high" {
		t.Errorf("effort() = %q, want the configured high", got)
	}
}

func TestShouldClearOverridesWhenNewSessionStarts(t *testing.T) {
	a := &App{opts: Options{Model: "test/m", Effort: "low"}}
	a.modelOverrideSet("test/m2")
	a.effortOverrideSet("max")

	a.newSession()

	if got := a.modelOverrideValue(); got != "" {
		t.Errorf("modelOverride = %q, want cleared", got)
	}
	if got := a.effortOverrideValue(); got != "" {
		t.Errorf("effortOverride = %q, want cleared", got)
	}
}
