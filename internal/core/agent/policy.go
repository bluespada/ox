package agent

import "github.com/bluespada/ox/internal/config"

// CompactionPolicy maps compaction settings and the session selection to the
// compactor policy. A configured compaction model replaces the session
// selection; its effort falls back to the configured default effort when the
// session never chose one.
func CompactionPolicy(snapshot *config.Snapshot, selection Selection) CompactionConfig {
	var compaction *config.Compaction
	if snapshot != nil && snapshot.Settings != nil {
		compaction = snapshot.Settings.Compaction
	}
	model, effort := selection.Model, selection.Effort
	trigger := 0
	if compaction != nil {
		trigger = compaction.TriggerPercent
		if compaction.Model != "" {
			model, effort = compaction.Model, compaction.Effort
		} else if compaction.Effort != "" && effort == "" {
			effort = compaction.Effort
		}
	}
	_ = trigger
	return CompactionConfig{
		Enabled:          compaction.EnabledValue(),
		TriggerPercent:   compactionTrigger(compaction),
		KeepRecentTokens: compaction.KeepRecentTokensValue(),
		Model:            model,
		Effort:           effort,
	}
}

func compactionTrigger(c *config.Compaction) int {
	if c == nil {
		return 0
	}
	return c.TriggerPercent
}
