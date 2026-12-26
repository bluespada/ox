package transcript

import (
	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"
)

// Info draws a muted system note, such as a slash command reply.
type Info struct {
	Colors uikit.Colors
	Note   string
}

// Render implements ranch.Component.
func (i Info) Render() ranch.Element {
	return ranch.Box{
		Style:    ranch.BoxStyle{Padding: ranch.Padding{Left: 2}},
		Children: []ranch.Element{ranch.Text{Style: ranch.TextStyle{Color: i.Colors.Muted}, Child: i.Note}},
	}
}
