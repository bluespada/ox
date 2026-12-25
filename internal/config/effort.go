package config

import "github.com/bluespada/ox/internal/schema/transport"

// EffortLevels are the reasoning effort values the providers accept, lowest
// first. "off" turns reasoning off; the rest map onto each provider's own
// budget or effort knob.
var EffortLevels = transport.EffortLevels

// ValidEffort reports whether level is one of EffortLevels.
func ValidEffort(level string) bool { return transport.ValidEffort(level) }

// ModelEfforts returns the levels model offers. A model with none configured
// offers every accepted level.
func (m Model) ModelEfforts() []string {
	if len(m.Efforts) == 0 {
		return EffortLevels
	}
	return m.Efforts
}

// FitEffort maps a saved or flag effort onto the levels model offers: the
// level itself when offered, else the highest offered level at or below it on
// EffortLevels, else the lowest offered level. An empty wish returns empty.
func FitEffort(model Model, wish string) string {
	levels := model.ModelEfforts()
	if wish == "" || len(levels) == 0 {
		return wish
	}
	for _, level := range levels {
		if level == wish {
			return wish
		}
	}
	rank := func(level string) int {
		for i, value := range EffortLevels {
			if value == level {
				return i
			}
		}
		return -1
	}
	wishRank := rank(wish)
	if wishRank < 0 {
		return levels[0]
	}
	best := ""
	bestRank := -1
	lowest := levels[0]
	lowestRank := rank(lowest)
	for _, level := range levels {
		r := rank(level)
		if r < 0 {
			continue
		}
		if r <= wishRank && r > bestRank {
			best, bestRank = level, r
		}
		if r < lowestRank {
			lowest, lowestRank = level, r
		}
	}
	if best != "" {
		return best
	}
	return lowest
}

// EffortOffered reports whether model offers level.
func EffortOffered(model Model, level string) bool {
	for _, offered := range model.ModelEfforts() {
		if offered == level {
			return true
		}
	}
	return false
}
