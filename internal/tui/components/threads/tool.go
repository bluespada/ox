package threads

import (
	"fmt"

	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"
)

// renderTool renders one tool call row.
func renderTool(item Item, colors uikit.Colors) ranch.Element {
	label := item.Name
	if item.Text != "" {
		label = fmt.Sprintf("%s %s", item.Name, item.Text)
	}
	return ranch.Label("• "+label, ranch.TextStyle{Color: colors.Muted})
}
