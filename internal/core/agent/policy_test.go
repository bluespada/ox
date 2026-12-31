package agent

import (
	"testing"

	"github.com/bluespada/ox/internal/config"
)

func TestShouldMapCompactionDefaultsWhenNothingConfigured(t *testing.T) {
	snapshot := &config.Snapshot{Settings: &config.Settings{
		DefaultModel: "openai/base",
	}}
	cfg := CompactionPolicy(snapshot, Selection{Model: "openai/base", Effort: "high"})
	if !cfg.Enabled || cfg.KeepRecentTokens != 20000 || cfg.TriggerPercent != 0 {
		t.Fatalf("policy = %+v, want enabled keep 20000 derived trigger", cfg)
	}
	if cfg.Model != "openai/base" || cfg.Effort != "high" {
		t.Fatalf("policy model/effort = %q/%q, want session selection openai/base high", cfg.Model, cfg.Effort)
	}
}

func TestShouldUseConfiguredEffortWhenSessionEffortEmpty(t *testing.T) {
	snapshot := &config.Snapshot{Settings: &config.Settings{
		Compaction: &config.Compaction{Model: "openai/small", Effort: "low"},
	}}
	cfg := CompactionPolicy(snapshot, Selection{})
	if cfg.Model != "openai/small" || cfg.Effort != "low" {
		t.Fatalf("policy model/effort = %q/%q, want openai/small low", cfg.Model, cfg.Effort)
	}
}
