package tools

import (
	"encoding/json"

	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"
)

// View is what a tool's renderers read to draw one call row: the active
// theme. A tool renders its own row, so a new tool ships its own view.
type View struct {
	// Colors is the active theme.
	Colors *uikit.Colors
}

// Renderer collects the hooks a tool definition carries, so a presentation
// resolves one renderer per tool.
type Renderer struct {
	Call   func(View, json.RawMessage) []ranch.Span
	Result func(View, json.RawMessage, string) []ranch.Element
	Meta   func(View, json.RawMessage, string) []ranch.Span
}
