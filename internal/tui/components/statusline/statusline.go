// Package statusline renders the rarely changing session state from app.UI
// and hosts the footer overlay element components draw in its place.
package statusline

import (
	"strings"

	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"

	tuistate "github.com/bluespada/ox/internal/tui/state"
)

// SetOverlay draws el in place of the status line while a component owns the
// footer rows, such as an open completion picker. Any component can build the
// element, so each picker carries its own hints. A nil element reveals the
// status line again.
func SetOverlay(el ranch.Element) {
	tuistate.StatusOverlay.Update(func(s *tuistate.OverlayState) {
		s.Element = el
		s.Version++
	})
}

// ClearOverlay removes the footer overlay.
func ClearOverlay() {
	SetOverlay(nil)
}

// Covered reports whether a component currently covers the status line.
func Covered() bool {
	return tuistate.StatusOverlay.Get().Element != nil
}

// Component reads the global UI store directly.
type Component struct{}

// New returns a status line.
func New() *Component { return &Component{} }

// Render implements ranch.Component. It returns the footer overlay element
// while a component covers the status line.
func (c *Component) Render() ranch.Element {
	model := ranch.Use(tuistate.UI, func(s *tuistate.UIState) string { return s.Model })
	effort := ranch.Use(tuistate.UI, func(s *tuistate.UIState) string { return s.Effort })
	cwd := ranch.Use(tuistate.UI, func(s *tuistate.UIState) string { return s.CWD })
	session := ranch.Use(tuistate.UI, func(s *tuistate.UIState) string { return s.Session })
	_ = ranch.Use(tuistate.StatusOverlay, func(s *tuistate.OverlayState) uint64 { return s.Version })
	if overlay := tuistate.StatusOverlay.Get().Element; overlay != nil {
		return overlay
	}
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
		return ranch.Text{Child: ""}
	}
	return ranch.Label(strings.Join(parts, "  "), ranch.TextStyle{Color: colors.Muted})
}
