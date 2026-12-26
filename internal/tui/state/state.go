// Package state holds the TUI's global UI state.
package state

import "github.com/bluespada/ranch"

// UIState is the rarely changing UI state that ranch components read directly
// through the package-level UI store.
type UIState struct {
	Session string
	CWD     string
	Model   string
	Effort  string
}

// UI is the package-level store for rarely changing UI state. Components read
// one field with ranch.Use(state.UI, func(s *state.UIState) string { ... }).
var UI = ranch.NewStore(UIState{})
