package commands

import (
	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"
)

// Hints returns the footer hint row for the command completion picker: the
// arrows move the selection, Enter runs the selected command, and Tab completes
// it into the prompt. The status line draws this element in its place while the
// picker is open. Tab takes two cells like a tab stop, so its icon gets an
// extra cell before the label.
func Hints() ranch.Element {
	colors := uikit.UseColors()
	return ranch.Box{
		Style: ranch.BoxStyle{Flex: ranch.StyleFlexRow, Gap: 1},
		Children: []ranch.Element{
			hint("↕", "move", 1, colors),
			hint("↵", "run", 1, colors),
			hint("⇥", "complete", 2, colors),
		},
	}
}

func hint(icon, label string, width int, colors uikit.Colors) ranch.Element {
	return ranch.Box{
		Style: ranch.BoxStyle{Flex: ranch.StyleFlexRow, Gap: 1},
		Children: []ranch.Element{
			ranch.Box{
				Style:    ranch.BoxStyle{Flex: ranch.StyleFlexRow, Width: width},
				Children: []ranch.Element{ranch.Text{Style: ranch.TextStyle{Color: colors.Accent}, Child: icon}},
			},
			ranch.Text{Style: ranch.TextStyle{Color: colors.Muted}, Child: label},
		},
	}
}
