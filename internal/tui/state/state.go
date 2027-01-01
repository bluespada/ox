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

// ViewState is the transcript display toggles. ToolsExpanded draws each tool
// call row with its whole args or result instead of the clipped one-line label;
// ShowReasoning draws settled reasoning rows with their text instead of the
// "Thought for Ns" summary. Whether a pane owns the keyboard is derived from
// that pane's own store, never stored here.
type ViewState struct {
	ToolsExpanded bool
	ShowReasoning bool
}

// View is the package-level store for the transcript display toggles: Ctrl+O
// flips ToolsExpanded and Ctrl+T flips ShowReasoning.
var View = ranch.NewStore(ViewState{})
