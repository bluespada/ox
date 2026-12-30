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

// ViewState is the transcript display toggles plus whether an overlay pane
// is open. ToolsExpanded draws each tool call row with its whole args or
// result instead of the clipped one-line label; ShowReasoning draws settled
// reasoning rows with their text instead of the "Thought for Ns" summary.
// PaneOpen is true while a pane that owns Escape (the completion menu or the
// resume picker) is open, so cancelTurn refuses to cancel the turn: the Esc
// that closes the pane must never also cancel it. The app layer sets it in
// openCompletions/closeCompletions and openResume/closeResume.
type ViewState struct {
	ToolsExpanded bool
	ShowReasoning bool
	PaneOpen      bool
	PaneClosedMs  int64
}

// View is the package-level store for the transcript display toggles: Ctrl+O
// flips ToolsExpanded and Ctrl+T flips ShowReasoning.
var View = ranch.NewStore(ViewState{})
