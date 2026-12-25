package state

import (
	"github.com/bluespada/ox/internal/schema/transport"
)

// UsageRecord is one saved response's usage, read back when a session is
// resumed. ContextWindow is the window of the model that answered, zero when
// unknown.
type UsageRecord struct {
	Usage         transport.Usage
	ContextWindow int
}

// StatusFigures is the status line's restored state: the summed spend and
// the newest request that reported a prompt, with its context window.
type StatusFigures struct {
	Usage         *transport.Usage
	LastUsage     *transport.Usage
	ContextUsed   int
	ContextWindow int
}

// RollupUsage folds saved usage records into the status figures, oldest
// first: spend sums every response, context used and the window follow the
// newest response, and LastUsage is the newest response that reported a
// prompt, so the cache hit share matches the last request.
func RollupUsage(records []UsageRecord) StatusFigures {
	var figures StatusFigures
	for _, record := range records {
		usage := record.Usage
		total := transport.Usage{}
		var cost transport.Cost
		if prev := figures.Usage; prev != nil {
			total = *prev
			if prev.Cost != nil {
				cost = *prev.Cost
			}
		}
		total.Input += usage.Input
		total.Output += usage.Output
		total.CacheRead += usage.CacheRead
		total.CacheWrite += usage.CacheWrite
		if usage.Cost != nil {
			cost.Input += usage.Cost.Input
			cost.Output += usage.Cost.Output
			cost.CacheRead += usage.Cost.CacheRead
			cost.CacheWrite += usage.Cost.CacheWrite
			cost.Total += usage.Cost.Total
			total.Cost = &cost
		}
		figures.Usage = &total
		if usage.Input+usage.CacheRead+usage.CacheWrite > 0 {
			copied := usage
			figures.LastUsage = &copied
		}
		if record.ContextWindow > 0 {
			figures.ContextWindow = record.ContextWindow
		}
		figures.ContextUsed = usage.TotalTokens
	}
	return figures
}

// ResetStatusFigures replaces the status line's figures with figures, used
// when a session is resumed or a new one starts.
func ResetStatusFigures(s *Store, figures StatusFigures) {
	s.Update(func(st *State) {
		st.Status.Usage = figures.Usage
		st.Status.LastUsage = figures.LastUsage
		st.Status.ContextUsed = figures.ContextUsed
		st.Status.ContextWindow = figures.ContextWindow
	})
}

// ToggleShortcuts opens or closes the shortcut help panel.
func ToggleShortcuts(s *Store) {
	s.Update(func(st *State) { st.Shortcuts = !st.Shortcuts })
}

// CloseShortcuts hides the shortcut help panel and reports whether it was open.
func CloseShortcuts(s *Store) bool {
	closed := false
	s.Update(func(st *State) {
		if st.Shortcuts {
			st.Shortcuts = false
			closed = true
		}
	})
	return closed
}

// UpdateUsage folds one response's usage into the status figures: Usage sums
// every response, LastUsage becomes it when it reported a prompt, and the
// context window follows the model that answered.
func UpdateUsage(s *Store, usage *transport.Usage, contextWindow int) {
	if usage == nil {
		return
	}
	s.Update(func(st *State) {
		figures := RollupUsage([]UsageRecord{{Usage: *usage, ContextWindow: contextWindow}})
		st.Status.Usage = addUsage(st.Status.Usage, figures.Usage)
		if figures.LastUsage != nil {
			st.Status.LastUsage = figures.LastUsage
		}
		if figures.ContextWindow > 0 {
			st.Status.ContextWindow = figures.ContextWindow
		}
		st.Status.ContextUsed = figures.ContextUsed
		// Per request, not per session: each response replaces the loading
		// indicator's counts, and the status bar owns the session totals.
		st.Status.TurnInput = usage.Input + usage.CacheRead + usage.CacheWrite
		st.Status.TurnOutput = usage.Output
	})
}

// addUsage adds one response's usage to a running total.
func addUsage(prev, next *transport.Usage) *transport.Usage {
	if prev == nil {
		return next
	}
	if next == nil {
		return prev
	}
	total := *prev
	if prev.Cost != nil || next.Cost != nil {
		cost := transport.Cost{}
		if prev.Cost != nil {
			cost = *prev.Cost
		}
		if next.Cost != nil {
			cost.Input += next.Cost.Input
			cost.Output += next.Cost.Output
			cost.CacheRead += next.Cost.CacheRead
			cost.CacheWrite += next.Cost.CacheWrite
			cost.Total += next.Cost.Total
		}
		total.Cost = &cost
	}
	total.Input += next.Input
	total.Output += next.Output
	total.CacheRead += next.CacheRead
	total.CacheWrite += next.CacheWrite
	return &total
}
