// Package composer renders the prompt input and owns its submit keys.
package composer

import (
	"errors"
	"slices"
	"strings"

	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"

	"github.com/bluespada/ox/internal/tui/complete"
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
	Sources  complete.Sources
	OnSubmit func(prompt string)
	OnFlush  func() (text string, ok bool)
	OnCancel func()
	OnQuit   func()
	// OnModalKey offers a key to the modal that owns the composer while it
	// is open, such as the /resume picker. Returning true consumes the key.
	OnModalKey func(ranch.Key) bool
	// OnDraftChange runs after an edit changes the draft, so a query menu
	// filtering by the draft can reload its rows.
	OnDraftChange func(draft string)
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
		Placeholder: "Message ox",
		Value:       draft,
		Cursor:      &cursor,
		Focused:     true,
		OnChange: func(value string) {
			state.SetDraft(c.Store, value)
			if c.OnDraftChange != nil {
				c.OnDraftChange(value)
			}
		},
		OnCursorChange: func(cursor ranch.InputCursor) {
			state.SetCursor(c.Store, cursor)
			c.refresh()
		},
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
		// The /resume picker reads the draft as its filter and owns the
		// navigation keys, so typing edits the draft and other keys go to it.
		if c.Store.Get().Sessions.Open {
			if key.Mods == 0 && c.OnModalKey != nil && c.OnModalKey(key) {
				return x, y, nil
			}
			return 0, 0, errNotCursorKey
		}
		// ? toggles the shortcut help from an empty draft, like a which-key
		// map; inside a prompt it types the question mark itself.
		if key.Mods == 0 && key.Code == '?' {
			current := c.Store.Get()
			if current.Shortcuts || current.Draft == "" {
				state.ToggleShortcuts(c.Store)
				return x, y, nil
			}
		}
		if key.Mods == 0 {
			switch key.Code {
			case ranch.KeyEnter:
				if c.runCommand() {
					return x, y, nil
				}
				if c.accept() {
					caret := c.Store.Get().Cursor
					return caret.X, caret.Y, nil
				}
				c.submit()
				return x, y, nil
			case ranch.KeyTab:
				if c.accept() {
					caret := c.Store.Get().Cursor
					return caret.X, caret.Y, nil
				}
			case ranch.KeyUp:
				if c.moveMenu(-1) {
					return x, y, nil
				}
			case ranch.KeyDown:
				if c.moveMenu(1) {
					return x, y, nil
				}
			case ranch.KeyEsc:
				if c.dismiss() {
					return x, y, nil
				}
			}
		}
		return 0, 0, errNotCursorKey
	}
}

// OnKey implements ranch.KeyHandler. Plain Enter runs the selected /command or
// completion, or submits the draft. Up, Down, and Tab move or accept the menu.
// Escape dismisses the shortcuts or menu first, then cancels a busy turn.
// Ctrl+Down flushes the queue into the draft. Control-C clears the draft, then
// cancels a busy turn, then quits.
func (c *Component) OnKey(key ranch.Key) bool {
	if key.Kind == ranch.KeyRelease {
		return false
	}
	// The /resume picker owns every key while it is open and sits after the
	// composer in the slot order, so the composer stays out of its way.
	if c.Store.Get().Sessions.Open {
		return false
	}
	if key.Code == ranch.KeyEsc && key.Mods == 0 && state.CloseShortcuts(c.Store) {
		return true
	}
	if isCtrlC(key) {
		c.ctrlC()
		return true
	}
	if key.Code == ranch.KeyEsc && key.Mods == 0 {
		if c.dismiss() {
			return true
		}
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
	if key.Mods == 0 {
		switch key.Code {
		case ranch.KeyUp:
			return c.moveMenu(-1)
		case ranch.KeyDown:
			return c.moveMenu(1)
		case ranch.KeyTab:
			return c.accept()
		}
	}
	if key.Code != ranch.KeyEnter || key.Mods != 0 {
		return false
	}
	if c.runCommand() {
		return true
	}
	if c.accept() {
		return true
	}
	c.submit()
	return true
}

// composer returns the store's composer transitions.
func (c *Component) composer() state.Composer { return state.Composer{Store: c.Store} }

// refresh recomputes the menu for the draft and caret. OnCursorChange runs
// after an edit too, so the menu follows the token under the caret.
func (c *Component) refresh() {
	current := c.Store.Get()
	if current.Sessions.Open {
		return
	}
	match, ok := complete.Detect(c.Sources, current.Draft, current.Cursor)
	menu := state.Menu{}
	if ok {
		menu = state.Menu{Kind: match.Kind, Start: match.Start, End: match.End, Items: match.Items}
	}
	if menu.Kind == current.Menu.Kind && menu.Start == current.Menu.Start && menu.End == current.Menu.End &&
		menu.Selected == current.Menu.Selected && slices.Equal(menu.Items, current.Menu.Items) {
		return
	}
	c.composer().Edit(current.Draft, current.Cursor, menu)
}

// moveMenu moves the menu selection and reports whether it handled the key.
func (c *Component) moveMenu(delta int) bool { return c.composer().Move(delta) }

// dismiss closes the menu and reports whether it was open.
func (c *Component) dismiss() bool { return c.composer().Close() }

// runCommand submits the selected command straight from the menu when Enter
// is pressed on a /command token, so /q runs /quit without first inserting it
// into the draft. Other tokens still complete into the draft on Enter.
func (c *Component) runCommand() bool {
	menu := c.Store.Get().Menu
	if len(menu.Items) == 0 || menu.Kind != complete.KindCommand {
		return false
	}
	c.accept()
	c.submit()
	c.composer().ReplaceDraft("")
	return true
}

// accept applies the selected completion into the draft and reports whether
// the menu was open. The caret lands after the inserted value so typing
// continues where the suggestion ended.
func (c *Component) accept() bool { return c.composer().Accept() }

// isCtrlC reports whether key is Control-C, either the control character a
// legacy terminal sends or c with the control modifier a Kitty terminal sends.
func isCtrlC(key ranch.Key) bool {
	return key.Code == 0x03 || (key.Code == ranch.KeyC && key.Mods.Contains(ranch.ModCtrl))
}

// ctrlC clears a non-empty draft, else cancels a busy turn, else quits.
func (c *Component) ctrlC() {
	if c.composer().ClearDraft() {
		return
	}
	if c.Store.Get().Status.Busy {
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
	c.composer().ReplaceDraft(text)
}

// submit hands the trimmed draft to OnSubmit. The controller clears the draft
// once it accepts the message.
func (c *Component) submit() {
	prompt := strings.TrimSpace(c.Store.Get().Draft)
	if prompt == "" {
		return
	}
	c.composer().Close()
	if c.OnSubmit != nil {
		c.OnSubmit(prompt)
	}
}
