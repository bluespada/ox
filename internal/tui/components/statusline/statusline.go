package statusline

import (
	"fmt"

	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"

	"github.com/bluespada/ox/internal/protocol"
	"github.com/bluespada/ox/internal/tui/state"
	"github.com/bluespada/ox/internal/util/format"
)

// SetOverlay draws el in place of the status line while a component owns the
// footer rows, such as an open completion picker. Any component can build the
// element, so each picker carries its own hints. A nil element reveals the
// status line again.
func SetOverlay(el ranch.Element) {
	state.StatusOverlay.Update(func(s *state.OverlayState) {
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
	return state.StatusOverlay.Get().Element != nil
}

// statusRows is the fixed footer height the status line and its overlays
// share.
const statusRows = 2

// Component reads the global UI store directly.
type Component struct{}

// New returns a status line.
func New() *Component { return &Component{} }

// overlayView is the footer overlay read as one tracked value. Version decides
// equality so the element itself is never compared, and reading the element
// through the selector records the dependency that wakes the scope.
type overlayView struct {
	Element ranch.Element
	Version uint64
}

func sameOverlay(a, b overlayView) bool { return a.Version == b.Version }

// Render implements ranch.Component. It returns the footer overlay element
// while a component covers the status line; otherwise it draws two rows: the
// working directory on the left with the model and effort on the right, and
// the usage metrics right-aligned under them.
func (c *Component) Render() ranch.Element {
	model := ranch.Use(state.UI, func(s *state.UIState) string { return s.Model })
	effort := ranch.Use(state.UI, func(s *state.UIState) string { return s.Effort })
	cwd := ranch.Use(state.UI, func(s *state.UIState) string { return s.CWD })
	usage := state.Usage.Use()
	overlay := ranch.UseEqual(state.StatusOverlay, func(s *state.OverlayState) overlayView {
		return overlayView{Element: s.Element, Version: s.Version}
	}, sameOverlay)
	if overlay.Element != nil {
		// The overlay keeps the status line's two rows so swapping the footer
		// never changes the shell's height.
		return ranch.Box{
			Style:    ranch.BoxStyle{Flex: ranch.StyleFlexCol, Height: statusRows, Shrink: 0},
			Children: []ranch.Element{overlay.Element},
		}
	}
	colors := uikit.UseColors()

	return ranch.Box{
		Style: ranch.BoxStyle{Flex: ranch.StyleFlexCol},
		Children: []ranch.Element{
			ranch.Box{
				Style: ranch.BoxStyle{Flex: ranch.StyleFlexRow, Justify: ranch.JustifySpaceBetween},
				Children: []ranch.Element{
					ranch.Box{
						Style: ranch.BoxStyle{Flex: ranch.StyleFlexRow, Shrink: 1},
						Children: []ranch.Element{ranch.Text{
							Style: ranch.TextStyle{
								Color: colors.Muted,
								Wrap:  ranch.WrapStyle{Overflow: ranch.TextOverflowEllipsis, MaxLine: 1},
							},
							Child: shortCWD(cwd),
						}},
					},
					ranch.Box{
						Style: ranch.BoxStyle{Flex: ranch.StyleFlexRow, Gap: 1},
						Children: []ranch.Element{
							ranch.Text{Style: ranch.TextStyle{Color: colors.Accent, Bold: true}, Child: model},
							ranch.Text{Style: ranch.TextStyle{Color: colors.Secondary}, Child: effort},
						},
					},
				},
			},
			ranch.Box{
				Style: ranch.BoxStyle{Flex: ranch.StyleFlexRow, Justify: ranch.JustifySpaceBetween},
				Children: []ranch.Element{
					ranch.Text{Child: " "},
					ranch.Box{
						Style:    ranch.BoxStyle{Flex: ranch.StyleFlexRow, Gap: 1},
						Children: metrics(usage, colors),
					},
				},
			},
		},
	}
}

// metrics renders the usage row's items joined by a middot. Items with no
// value are skipped, so a fresh session shows only the cost placeholder.
func metrics(usage protocol.UsageState, colors uikit.Colors) []ranch.Element {
	var children []ranch.Element
	add := func(value string, color ranch.Color, bold bool) {
		if value == "" {
			return
		}
		if len(children) > 0 {
			children = append(children, ranch.Text{Style: ranch.TextStyle{Color: colors.Dim}, Child: "·"})
		}
		children = append(children, ranch.Text{Style: ranch.TextStyle{Color: color, Bold: bold}, Child: value})
	}
	if usage.ContextWindow > 0 {
		percent := usage.ContextUsed * 100 / usage.ContextWindow
		color := colors.Muted
		if percent > 90 {
			color = colors.Danger
		} else if percent > 70 {
			color = colors.Warning
		}
		add(fmt.Sprintf("%s/%s (%d%%)", format.Tokens(usage.ContextUsed), format.Tokens(usage.ContextWindow), percent), color, false)
	}
	if usage.Session.Input > 0 || usage.Session.Output > 0 {
		add(fmt.Sprintf("↑%s ↓%s", format.Tokens(usage.Session.Input), format.Tokens(usage.Session.Output)), colors.Muted, false)
	}
	if usage.Session.CacheRead > 0 || usage.Session.CacheWrite > 0 {
		prompt := usage.Session.Input + usage.Session.CacheRead + usage.Session.CacheWrite
		if prompt > 0 {
			add(fmt.Sprintf("⇄ %d%%", usage.Session.CacheRead*100/prompt), colors.Muted, false)
		}
	}
	if usage.Turns > 0 {
		add(fmt.Sprintf("T%d", usage.Turns), colors.Muted, false)
	}
	cost := "$0.0"
	if usage.Session.Cost != nil {
		cost = format.Money(usage.Session.Cost.Total)
	}
	add(cost, colors.Accent, true)
	return children
}