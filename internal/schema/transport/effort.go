package transport

import (
	"errors"
	"strings"
)

// ErrThinkingBudgetTooSmall reports an output limit that cannot fit the
// requested thinking budget and a minimum answer.
var ErrThinkingBudgetTooSmall = errors.New("transport: max output too small for thinking budget")

// EffortLevels are the accepted reasoning effort levels, lowest first.
var EffortLevels = []string{"off", "minimal", "low", "medium", "high", "xhigh", "max"}

// ValidEffort reports whether level is one of EffortLevels.
func ValidEffort(level string) bool {
	for _, value := range EffortLevels {
		if value == level {
			return true
		}
	}
	return false
}

// EffortEnabled reports whether effort selects reasoning. Empty, "off", and
// the legacy "none" alias disable it. Any non-empty level must be accepted or
// it returns ErrInvalidEffort.
func EffortEnabled(effort string) (bool, error) {
	level := strings.TrimSpace(effort)
	switch level {
	case "", "off", "none":
		return false, nil
	}
	if !ValidEffort(level) {
		return false, ErrInvalidEffort
	}
	return true, nil
}
