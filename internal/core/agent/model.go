package agent

import "sync/atomic"

// Selection is the model and effort a turn runs with: the runtime override,
// then the flag, then the settings default.
type Selection struct {
	Model  string
	Effort string
}

// ResolveSelection picks the model reference and effort from the override,
// the flag, and the configured defaults, in that order. An empty value at one
// level falls through to the next.
func ResolveSelection(override, flag, defaults Selection) Selection {
	return Selection{
		Model:  firstNonEmpty(override.Model, flag.Model, defaults.Model),
		Effort: firstNonEmpty(override.Effort, flag.Effort, defaults.Effort),
	}
}

// SelectionStore holds the model and effort chosen for the active session:
// the /model and /effort or --model and --effort choices, empty when the
// session follows the configured default. It is safe for concurrent use and
// takes no locks.
type SelectionStore struct {
	state atomic.Pointer[Selection]
}

// Override returns the current selection.
func (s *SelectionStore) Override() Selection {
	if p := s.state.Load(); p != nil {
		return *p
	}
	return Selection{}
}

func (s *SelectionStore) store(next Selection) { s.state.Store(&next) }

// SetModel records the /model choice.
func (s *SelectionStore) SetModel(ref string) {
	next := s.Override()
	next.Model = ref
	s.store(next)
}

// SetEffort records the /effort choice.
func (s *SelectionStore) SetEffort(level string) {
	next := s.Override()
	next.Effort = level
	s.store(next)
}

// Clear drops both choices, so the next session follows the flags and
// settings again.
func (s *SelectionStore) Clear() { s.state.Store(nil) }

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}
