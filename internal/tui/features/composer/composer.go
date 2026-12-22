// Package composer renders the prompt input and owns its submit key.
package composer

import (
	"errors"
	"strings"

	"github.com/bluespada/ox/internal/tui/state"
	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"
)

const composerMaxLines = 6

// errNotCursorKey lets a key fall through the cursor handler to the input's
// own editing and navigation handling.
var errNotCursorKey = errors.New("composer: not a cursor key")

// Component draws the rule-bordered prompt box, like the Claude Code shell.
// OnSubmit receives the trimmed prompt once the store recorded it.
type Component struct {
	Store    *state.Store
	OnSubmit func(prompt string)
	OnQuit   func()
}

// Render implements ranch.Component.
func (c *Component) Render() ranch.Element {
	draft := ranch.Use(c.Store, func(s *state.State) string { return s.Draft })
	cursor := ranch.Use(c.Store, func(s *state.State) ranch.InputCursor { return s.Cursor })
	colors := uikit.UseColors()
	input := ranch.Input{
		Style: ranch.InputStyle{
			Color:         colors.Foreground,
			Placeholder:   colors.Muted,
			Cursor:        colors.Accent,
			InputType:     ranch.InputTypeMultiLine,
			MaxLine:       composerMaxLines,
			CurPosHandler: c.cursorHandler(),
		},
		Placeholder:    "Message ox",
		Value:          draft,
		Cursor:         &cursor,
		Focused:        true,
		OnChange:       func(value string) { state.SetDraft(c.Store, value) },
		OnCursorChange: func(cursor ranch.InputCursor) { state.SetCursor(c.Store, cursor) },
	}
	return ranch.Box{
		Style: ranch.BoxStyle{Flex: ranch.StyleFlexCol},
		Children: []ranch.Element{
			ranch.Separator{Color: colors.BorderSubtle},
			input,
			ranch.Separator{Color: colors.BorderSubtle},
		},
	}
}

// cursorHandler makes plain Enter submit while the composer is multiline; the
// input inserts a newline for Enter itself, so Enter is intercepted here.
func (c *Component) cursorHandler() ranch.InputCursorHandler {
	return func(key ranch.Key, x, y int) (int, int, error) {
		if key.Kind == ranch.KeyRelease {
			return 0, 0, errNotCursorKey
		}
		if key.Code == ranch.KeyEnter && key.Mods == 0 {
			c.Submit()
			return x, y, nil
		}
		return 0, 0, errNotCursorKey
	}
}

// OnKey implements ranch.KeyHandler. Plain Enter submits for paths that reach
// the component handler instead of the input, and Control-C clears the draft
// instead of quitting; it quits only when the composer is empty and no turn is
// busy.
func (c *Component) OnKey(key ranch.Key) bool {
	if key.Kind == ranch.KeyRelease {
		return false
	}
	if isCtrlC(key) {
		c.ctrlC()
		return true
	}
	if key.Mods != 0 || key.Code != ranch.KeyEnter {
		return false
	}
	c.Submit()
	return true
}

// isCtrlC reports whether key is Control-C, either the control character a
// legacy terminal sends or c with the control modifier a Kitty terminal sends.
func isCtrlC(key ranch.Key) bool {
	return key.Code == 0x03 || (key.Code == ranch.KeyC && key.Mods.Contains(ranch.ModCtrl))
}

// ctrlC clears a non-empty draft; otherwise it quits unless a turn is busy.
func (c *Component) ctrlC() {
	current := c.Store.Get()
	if current.Draft != "" {
		state.SetDraft(c.Store, "")
		state.SetCursor(c.Store, ranch.InputCursor{})
		return
	}
	if current.Status.Busy {
		return
	}
	if c.OnQuit != nil {
		c.OnQuit()
	}
}

// Submit sends the current draft when it is non-empty and no turn is busy.
func (c *Component) Submit() {
	current := c.Store.Get()
	prompt := strings.TrimSpace(current.Draft)
	if prompt == "" || current.Status.Busy {
		return
	}
	state.Submit(c.Store, prompt)
	if c.OnSubmit != nil {
		c.OnSubmit(prompt)
	}
}
