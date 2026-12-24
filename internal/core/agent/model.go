package agent

import "sync"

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

// SelectionStore holds the runtime overrides chosen for the active session:
// the /model and /effort choices, empty when the session follows the flag
// or the configured default. It is safe for concurrent use.
type SelectionStore struct {
	mu       sync.RWMutex
	override Selection
}

// Override returns the current override.
func (s *SelectionStore) Override() Selection {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.override
}

// SetModel records the /model choice.
func (s *SelectionStore) SetModel(ref string) {
	s.mu.Lock()
	s.override.Model = ref
	s.mu.Unlock()
}

// SetEffort records the /effort choice.
func (s *SelectionStore) SetEffort(level string) {
	s.mu.Lock()
	s.override.Effort = level
	s.mu.Unlock()
}

// Clear drops both choices, so the next session follows the flags and
// settings again.
func (s *SelectionStore) Clear() {
	s.mu.Lock()
	s.override = Selection{}
	s.mu.Unlock()
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}
