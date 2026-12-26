package transcript

import (
	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"
	"github.com/bluespada/ranch-ui-kit/components"

	"github.com/bluespada/ox/internal/tui/state"
)

// Row draws one transcript entry through the component for its role. Animate
// is true while the turn runs: only then does a pending row pulse or stream,
// so a pending entry left on an idle screen draws still.
type Row struct {
	Entry    state.Entry
	Markdown *components.Markdown
	Colors   uikit.Colors
	Width    int
	SinceMs  int
	Animate  bool
}

// Render implements ranch.Component.
func (r Row) Render() ranch.Element {
	switch r.Entry.Role {
	case state.RoleUser:
		return User{Colors: r.Colors, Prompt: r.Entry.Text}.Render()
	case state.RoleAssistant:
		return Assistant{
			Entry:    r.Entry,
			Markdown: r.Markdown,
			Colors:   r.Colors,
			Width:    r.Width,
			SinceMs:  r.SinceMs,
			Animate:  r.Animate,
		}.Render()
	case state.RoleTool:
		return Tool{Entry: r.Entry, Colors: r.Colors, Animate: r.Animate}.Render()
	case state.RoleCompact:
		return Compact{Entry: r.Entry, Markdown: r.Markdown, Colors: r.Colors, Width: r.Width}.Render()
	default:
		return Info{Colors: r.Colors, Note: r.Entry.Text}.Render()
	}
}

// rowFor builds the rendered element for one entry.
func rowFor(entry state.Entry, md *components.Markdown, colors uikit.Colors, width, sinceMs int, animate bool) ranch.Element {
	return Row{
		Entry:    entry,
		Markdown: md,
		Colors:   colors,
		Width:    width,
		SinceMs:  sinceMs,
		Animate:  animate,
	}.Render()
}
