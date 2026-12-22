// Package composer renders the prompt input and owns its submit keys.
package composer

import (
	"errors"
	"strings"

	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"

	"github.com/bluespada/ox/internal/tui/state"
)

const composerMaxLines = 6

// errNotCursorKey lets a key fall through the cursor handler to the input's
// own editing and navigation handling.
var errNotCursorKey = errors.New("composer: not a cursor key")

// Component draws the rule-bordered prompt box, like the Claude Code shell.
// OnSubmit receives the trimmed prompt. The controller decides whether it
// starts a turn or queues it as steering while a turn runs, matching pi:
// Enter always steers during a turn, there is no separate follow-up key.
// OnFlush moves every queued message back into the draft.
type Component struct {
	Store    *state.Store
	OnSubmit func(prompt string)
	OnFlush  func() (text string, ok bool)
	OnCancel func()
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
			c.submit()
			return x, y, nil
		}
		return 0, 0, errNotCursorKey
	}
}

// OnKey implements ranch.KeyHandler. Plain Enter submits, Ctrl+Down flushes
// the queue into the draft, Escape cancels a busy turn, and Control-C clears
// the draft, then cancels a busy turn, then quits.
func (c *Component) OnKey(key ranch.Key) bool {
	if key.Kind == ranch.KeyRelease {
		return false
	}
	if isCtrlC(key) {
		c.ctrlC()
		return true
	}
	if key.Code == ranch.KeyEsc && key.Mods == 0 {
		if c.Store.Get().Status.Busy {
			if c.OnCancel != nil {
				c.OnCancel()
			}
			return true
		}
		return false
	}
	if key.Code == ranch.KeyDown && key.Mods == ranch.ModCtrl {
		c.flush()
		return true
	}
	if key.Code != ranch.KeyEnter || key.Mods != 0 {
		return false
	}
	c.submit()
	return true
}

// isCtrlC reports whether key is Control-C, either the control character a
// legacy terminal sends or c with the control modifier a Kitty terminal sends.
func isCtrlC(key ranch.Key) bool {
	return key.Code == 0x03 || (key.Code == ranch.KeyC && key.Mods.Contains(ranch.ModCtrl))
}

// ctrlC clears a non-empty draft, else cancels a busy turn, else quits.
func (c *Component) ctrlC() {
	current := c.Store.Get()
	if current.Draft != "" {
		state.SetDraft(c.Store, "")
		state.SetCursor(c.Store, ranch.InputCursor{})
		return
	}
	if current.Status.Busy {
		if c.OnCancel != nil {
			c.OnCancel()
		}
		return
	}
	if c.OnQuit != nil {
		c.OnQuit()
	}
}

// flush moves every queued message back into the draft.
func (c *Component) flush() {
	if c.OnFlush == nil {
		return
	}
	text, ok := c.OnFlush()
	if !ok {
		return
	}
	state.SetDraft(c.Store, text)
	state.SetCursor(c.Store, ranch.InputCursor{})
}

// submit hands the trimmed draft to OnSubmit. The controller clears the draft
// once it accepts the message.
func (c *Component) submit() {
	prompt := strings.TrimSpace(c.Store.Get().Draft)
	if prompt == "" {
		return
	}
	if c.OnSubmit != nil {
		c.OnSubmit(prompt)
	}
}
