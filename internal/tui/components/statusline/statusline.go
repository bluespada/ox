// Package statusline renders the rarely changing session state from app.UI.
package statusline

import (
	"strings"

	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"

	tuistate "github.com/bluespada/ox/internal/tui/state"
)

// Component reads the global UI store directly.
type Component struct{}

// New returns a status line.
func New() *Component { return &Component{} }

// Render implements ranch.Component.
func (c *Component) Render() ranch.Element {
	model := ranch.Use(tuistate.UI, func(s *tuistate.UIState) string { return s.Model })
	effort := ranch.Use(tuistate.UI, func(s *tuistate.UIState) string { return s.Effort })
	cwd := ranch.Use(tuistate.UI, func(s *tuistate.UIState) string { return s.CWD })
	session := ranch.Use(tuistate.UI, func(s *tuistate.UIState) string { return s.Session })
	colors := uikit.UseColors()

	var parts []string
	if model != "" {
		parts = append(parts, model)
	}
	if effort != "" {
		parts = append(parts, effort)
	}
	if cwd != "" {
		parts = append(parts, cwd)
	}
	if session != "" {
		parts = append(parts, session)
	}
	if len(parts) == 0 {
		return nil
	}
	return ranch.Label(strings.Join(parts, "  "), ranch.TextStyle{Color: colors.Muted})
}
