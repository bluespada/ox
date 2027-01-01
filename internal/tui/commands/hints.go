package commands

import (
	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"
)

// Hint is one icon and label pair in a picker footer. Width pads the icon
// cell, so a tab icon can take the two cells of a tab stop.
type Hint struct {
	Icon  string
	Label string
	Width int
}

// HintRow lays hints in a row: each icon in the accent color, each label
// muted. It lets every completion source build its own footer element.
func HintRow(hints ...Hint) ranch.Element {
	colors := uikit.UseColors()
	children := make([]ranch.Element, 0, len(hints))
	for _, item := range hints {
		children = append(children, hint(item.Icon, item.Label, max(item.Width, 1), &colors))
	}
	return ranch.Box{
		Style:    ranch.BoxStyle{Flex: ranch.StyleFlexRow, Gap: 1},
		Children: children,
	}
}

// Hints returns the footer hint row for the command completion picker: the
// arrows move the selection, Enter runs the selected command, and Tab completes
// it into the prompt. The status line draws this element in its place while the
// picker is open. Tab takes two cells like a tab stop, so its icon gets an
// extra cell before the label.
func Hints() ranch.Element {
	return HintRow(
		Hint{Icon: "↕", Label: "move", Width: 1},
		Hint{Icon: "↵", Label: "run", Width: 1},
		Hint{Icon: "⇥", Label: "complete", Width: 2},
	)
}

// ArgHints returns the footer hint row for a command argument picker: the
// arrows move the selection and Tab inserts the candidate.
func ArgHints() ranch.Element {
	return HintRow(
		Hint{Icon: "↕", Label: "move", Width: 1},
		Hint{Icon: "⇥", Label: "complete", Width: 2},
	)
}

// ResumeHints returns the footer hint row for the /resume picker: the arrows
// move the selection, Tab switches the scope tab, and Enter resumes the
// selected session.
// MCPHints returns the footer hint row for the /mcp picker.
func MCPHints() ranch.Element {
	return HintRow(
		Hint{Icon: "↕", Label: "move", Width: 1},
		Hint{Icon: "↵", Label: "manage", Width: 1},
		Hint{Icon: "⎋", Label: "back", Width: 1},
	)
}

func ResumeHints() ranch.Element {
	return HintRow(
		Hint{Icon: "↕", Label: "move", Width: 1},
		Hint{Icon: "⇥", Label: "scope", Width: 2},
		Hint{Icon: "↵", Label: "resume", Width: 1},
	)
}

func hint(icon, label string, width int, colors *uikit.Colors) ranch.Element {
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
