package config

import (
	"fmt"
	"strings"
)

// Default compaction bounds and derived thresholds.
const (
	DefaultCompactionKeepRecentTokens = 20000
	compactionLargeContext            = 200_000
	compactionLargeTriggerPercent     = 65
	compactionSmallTriggerPercent     = 85
)

// Compaction configures context compaction. Nil fields use the defaults;
// Enabled gates automatic compaction only, so a manual /compact always runs.
type Compaction struct {
	Enabled          *bool  `json:"enabled,omitempty"`
	TriggerPercent   int    `json:"triggerPercent,omitempty"`
	KeepRecentTokens int    `json:"keepRecentTokens,omitempty"`
	Model            string `json:"model,omitempty"`
	Effort           string `json:"effort,omitempty"`
}

// DefaultCompaction returns the compaction defaults: automatic compaction on,
// the threshold derived from the model window, and a recent-token keep budget.
func DefaultCompaction() Compaction {
	enabled := true
	return Compaction{Enabled: &enabled, KeepRecentTokens: DefaultCompactionKeepRecentTokens}
}

// EnabledValue reports whether automatic compaction is on.
func (c *Compaction) EnabledValue() bool {
	return c == nil || c.Enabled == nil || *c.Enabled
}

// KeepRecentTokensValue returns the number of recent tokens compaction keeps.
func (c *Compaction) KeepRecentTokensValue() int {
	if c == nil || c.KeepRecentTokens == 0 {
		return DefaultCompactionKeepRecentTokens
	}
	return c.KeepRecentTokens
}

// TriggerPercentFor returns the threshold percentage of the usable input
// window: the configured value, else 85 under a 200K window and 65 at or
// above it. A zero or unknown window returns 0, disabling the auto trigger.
func (c *Compaction) TriggerPercentFor(maxContext int) int {
	if c != nil && c.TriggerPercent > 0 {
		return c.TriggerPercent
	}
	switch {
	case maxContext <= 0:
		return 0
	case maxContext < compactionLargeContext:
		return compactionSmallTriggerPercent
	default:
		return compactionLargeTriggerPercent
	}
}

func (c *Compaction) validate() error {
	if c == nil {
		return nil
	}
	if c.TriggerPercent < 0 || c.TriggerPercent > 95 {
		return fmt.Errorf("%w: "+msgCompactionTriggerPercent, ErrInvalidSettings, c.TriggerPercent)
	}
	if c.KeepRecentTokens < 0 {
		return fmt.Errorf("%w: "+msgCompactionKeepRecent, ErrInvalidSettings)
	}
	if c.Model != "" {
		provider, model, ok := strings.Cut(c.Model, "/")
		if !ok || provider == "" || model == "" {
			return fmt.Errorf("%w: "+msgCompactionModelRef, ErrInvalidSettings, c.Model)
		}
	}
	if c.Effort != "" && !ValidEffort(c.Effort) {
		return fmt.Errorf("%w: "+msgCompactionEffort, ErrInvalidSettings, c.Effort)
	}
	return nil
}
