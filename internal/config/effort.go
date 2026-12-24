package config

import "slices"

// EffortLevels are the reasoning effort values the providers accept, lowest
// first. "off" turns reasoning off; the rest map onto each provider's own
// budget or effort knob.
var EffortLevels = []string{"off", "minimal", "low", "medium", "high", "xhigh", "max"}

// ValidEffort reports whether level is one of EffortLevels.
func ValidEffort(level string) bool { return slices.Contains(EffortLevels, level) }
