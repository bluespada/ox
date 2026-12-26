package transcript

import (
	"fmt"

	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"
)

// Notice marks where a live compaction dropped earlier history: the kept rows
// follow below it and the summary lands after them.
type Notice struct {
	Colors uikit.Colors
	Tokens int
}

// Render implements ranch.Component.
func (n Notice) Render() ranch.Element {
	label := fmt.Sprintf("[earlier messages compacted] %s tokens", tokenCount(n.Tokens))
	return ranch.Box{
		Style: ranch.BoxStyle{Flex: ranch.StyleFlexCol, Padding: ranch.Padding{Left: 2}},
		Children: []ranch.Element{
			ranch.Text{Style: ranch.TextStyle{Color: n.Colors.Accent, Bold: true}, Child: label},
			ranch.Text{Style: ranch.TextStyle{Color: n.Colors.Muted}, Child: "Messages before this point were compacted into the summary below."},
		},
	}
}
