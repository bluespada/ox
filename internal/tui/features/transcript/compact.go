package transcript

import (
	"fmt"
	"strconv"

	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"
	"github.com/bluespada/ranch-ui-kit/components"

	"github.com/bluespada/ox/internal/tui/state"
)

// Compact draws a compaction checkpoint: a one-line header with the before and
// after token counts, then the summary markdown the model now carries.
type Compact struct {
	Entry    state.Entry
	Markdown *components.Markdown
	Colors   uikit.Colors
	Width    int
}

// Render implements ranch.Component.
func (c Compact) Render() ranch.Element {
	label := fmt.Sprintf("[compacted] %s → %s tokens", tokenCount(c.Entry.TokensBefore), tokenCount(c.Entry.TokensAfter))
	children := []ranch.Element{
		ranch.Text{Style: ranch.TextStyle{Color: c.Colors.Accent, Bold: true}, Child: label},
	}
	if c.Entry.Text != "" {
		children = append(children, ranch.Box{
			Style:    ranch.BoxStyle{Padding: ranch.Padding{Left: 2}},
			Children: []ranch.Element{c.Markdown.Static(max(c.Width-2, 1))},
		})
	}
	return ranch.Box{Style: ranch.BoxStyle{Flex: ranch.StyleFlexCol}, Children: children}
}

// tokenCount formats a token count with thousands separators, matching the
// count pi shows on a compaction notice.
func tokenCount(n int) string {
	digits := strconv.Itoa(n)
	if n < 0 {
		return digits
	}
	for i := len(digits) - 3; i > 0; i -= 3 {
		digits = digits[:i] + "," + digits[i:]
	}
	return digits
}
