package threads

import (
	"fmt"

	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"
)

// toolRow is a tool call row. It keeps the row's local display state.
type toolRow struct{}

func (*toolRow) kind() Kind { return KindTool }

func (*toolRow) render(item Item, colors uikit.Colors, _ int) ranch.Element {
	label := item.Name
	if item.Text != "" {
		label = fmt.Sprintf("%s %s", item.Name, item.Text)
	}
	return ranch.Label("• "+label, ranch.TextStyle{Color: colors.Muted})
}
