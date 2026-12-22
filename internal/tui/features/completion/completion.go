// Package completion renders the suggestion menu under the composer and moves
// its selection on the arrow keys while it is open.
package completion

import (
	"slices"
	"strings"

	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"

	"github.com/bluespada/ox/internal/tui/state"
)

// maxVisible caps the rows the menu draws so a long list does not push the
// footer off the screen.
const maxVisible = 8

// Component draws one row per suggestion, the selected row highlighted.
type Component struct {
	Store *state.Store
}

// Render implements ranch.Component. A nil element hides the slot when the
// menu is closed.
func (c *Component) Render() ranch.Element {
	menu := ranch.Use(c.Store, func(s *state.State) state.Menu { return cloneMenu(s.Menu) })
	if len(menu.Items) == 0 {
		return nil
	}
	colors := uikit.UseColors()
	start := 0
	if menu.Selected >= maxVisible {
		start = menu.Selected - maxVisible + 1
	}
	end := min(start+maxVisible, len(menu.Items))
	rows := make([]ranch.Element, 0, end-start)
	for i := start; i < end; i++ {
		item := menu.Items[i]
		marker, markerColor := "  ", colors.Muted
		labelColor := colors.Muted
		if i == menu.Selected {
			marker, markerColor = "▸ ", colors.Accent
			labelColor = colors.Foreground
		}
		spans := []ranch.Span{
			{Text: marker, Style: ranch.TextStyle{Color: markerColor}},
			{Text: item.Label, Style: ranch.TextStyle{Color: labelColor}},
		}
		if item.Description != "" {
			spans = append(spans, ranch.Span{
				Text:  "  " + firstLine(item.Description),
				Style: ranch.TextStyle{Color: colors.Muted},
			})
		}
		rows = append(rows, ranch.Spans{Lines: [][]ranch.Span{spans}})
	}
	return ranch.Box{Style: ranch.BoxStyle{Flex: ranch.StyleFlexCol}, Children: rows}
}

func cloneMenu(menu state.Menu) state.Menu {
	menu.Items = slices.Clone(menu.Items)
	return menu
}

func firstLine(text string) string {
	if line, _, ok := strings.Cut(text, "\n"); ok {
		return line
	}
	return text
}

// OnKey implements ranch.KeyHandler. Up and Down move the selection while the
// menu is open; every other key falls through to typing.
func (c *Component) OnKey(key ranch.Key) bool {
	if key.Kind == ranch.KeyRelease || key.Mods != 0 {
		return false
	}
	if len(c.Store.Get().Menu.Items) == 0 {
		return false
	}
	switch key.Code {
	case ranch.KeyUp:
		state.MoveMenu(c.Store, -1)
		return true
	case ranch.KeyDown:
		state.MoveMenu(c.Store, 1)
		return true
	}
	return false
}
