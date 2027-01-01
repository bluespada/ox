package tui

import (
	"time"

	"github.com/bluespada/ranch"

	tuistate "github.com/bluespada/ox/internal/tui/state"
)

// keyChord is one key press: the key code plus the exact modifier set, so
// Ctrl+Down and plain Down stay distinct bindings.
type keyChord struct {
	code ranch.KeyCode
	mods ranch.Mods
}

// matches reports whether key is this chord. A lone Esc reaches the decoder as
// ESC ESC and picks up ModAlt, so Esc ignores that modifier; every other chord
// matches its modifier set exactly.
func (c keyChord) matches(key ranch.Key) bool {
	if c.code != key.Code {
		return false
	}
	if c.code == ranch.KeyEsc {
		return key.Mods&^ranch.ModAlt == c.mods
	}
	return key.Mods == c.mods
}

// keybind maps a chord to a named action. when gates the binding on the
// current screen state; the first matching binding wins, so a narrower scope
// such as an open completion menu sits above the global toggle bindings.
type keybind struct {
	name  string
	chord keyChord
	when  func(a *App) bool
	run   func(a *App)
	// repeat allows key-repeat events, for bindings whose action is a move.
	// A held key repeats its press, so a destructive or toggling binding
	// that ran on the first press must not run again on every repeat.
	repeat bool
}

func completionOpen(a *App) bool {
	return !sessionPicker(a) && !mcpPicker(a) && tuistate.Completions.Get().Open
}

func mcpPicker(a *App) bool {
	return tuistate.MCP.Get().Open
}

func sessionPicker(a *App) bool {
	return tuistate.Sessions.Get().Open
}

func queueDrainable(a *App) bool {
	return len(tuistate.Queue.Get().Items) > 0
}

// escGracePeriod bounds how long after a pane closes a further Esc is still
// treated as part of the Esc that closed the pane. A terminal without the
// Kitty protocol reports a held Esc as repeated presses, not KeyRepeat, so
// the second press would otherwise cancel the turn the first Esc only
// closed a pane for.
const escGracePeriod = 400 * time.Millisecond

// turnActive gates the Esc binding: an open pane (the resume picker or the
// completion menu) owns Escape, so the Esc that closes it never reaches the
// turn-cancel binding.
func turnActive(a *App) bool {
	return !sessionPicker(a) && !mcpPicker(a) && !completionOpen(a) && tuistate.Indicator.Get().Active
}

// keybinds is the whole keymap, checked top to bottom. The menu bindings come
// first so an open picker keeps Up, Down, Tab, Enter and Esc; the Esc that
// stops a turn only fires once the menu is closed.
var keybinds = []keybind{
	{
		name:   "mcp-up",
		chord:  keyChord{code: ranch.KeyUp},
		when:   mcpPicker,
		run:    func(a *App) { a.moveMCP(-1) },
		repeat: true,
	},
	{
		name:   "mcp-down",
		chord:  keyChord{code: ranch.KeyDown},
		when:   mcpPicker,
		run:    func(a *App) { a.moveMCP(1) },
		repeat: true,
	},
	{
		name:  "mcp-accept",
		chord: keyChord{code: ranch.KeyEnter},
		when:  mcpPicker,
		run:   func(a *App) { a.acceptMCP() },
	},
	{
		name:  "mcp-close",
		chord: keyChord{code: ranch.KeyEsc},
		when:  mcpPicker,
		run:   func(a *App) { a.backMCP() },
	},
	{
		name:   "resume-up",
		chord:  keyChord{code: ranch.KeyUp},
		when:   sessionPicker,
		run:    func(a *App) { a.moveResume(-1) },
		repeat: true,
	},
	{
		name:   "resume-down",
		chord:  keyChord{code: ranch.KeyDown},
		when:   sessionPicker,
		run:    func(a *App) { a.moveResume(1) },
		repeat: true,
	},
	{
		name:  "resume-scope",
		chord: keyChord{code: ranch.KeyTab},
		when:  sessionPicker,
		run:   func(a *App) { a.switchResumeTab(1 - tuistate.Sessions.Get().Tab) },
	},
	{
		name:  "resume-accept",
		chord: keyChord{code: ranch.KeyEnter},
		when:  sessionPicker,
		run:   func(a *App) { a.resumeSelected() },
	},
	{
		name:  "resume-close",
		chord: keyChord{code: ranch.KeyEsc},
		when:  sessionPicker,
		run:   func(a *App) { a.closeResume() },
	},
	{
		name:   "completion-up",
		chord:  keyChord{code: ranch.KeyUp},
		when:   completionOpen,
		run:    func(a *App) { a.shell.Completions.Move(-1) },
		repeat: true,
	},
	{
		name:   "completion-down",
		chord:  keyChord{code: ranch.KeyDown},
		when:   completionOpen,
		run:    func(a *App) { a.shell.Completions.Move(1) },
		repeat: true,
	},
	{
		name:  "completion-accept",
		chord: keyChord{code: ranch.KeyTab},
		when:  completionOpen,
		run:   func(a *App) { a.acceptCompletion() },
	},
	{
		name:  "completion-run",
		chord: keyChord{code: ranch.KeyEnter},
		when:  completionOpen,
		run:   func(a *App) { a.runCompletion() },
	},
	{
		name:  "completion-close",
		chord: keyChord{code: ranch.KeyEsc},
		when:  completionOpen,
		run:   func(a *App) { a.closeCompletions() },
	},
	{
		name:  "turn-cancel",
		chord: keyChord{code: ranch.KeyEsc},
		when:  turnActive,
		run:   func(a *App) { a.cancelTurn() },
	},
	{
		name:  "queue-drain",
		chord: keyChord{code: ranch.KeyDown, mods: ranch.ModCtrl},
		when:  queueDrainable,
		run:   func(a *App) { a.drainQueue() },
	},
	{
		name:  "interrupt",
		chord: keyChord{code: ranch.KeyC, mods: ranch.ModCtrl},
		run: func(a *App) {
			draft := a.Composer.Draft()
			if draft != "" {
				a.Composer.Replace(0, len(draft), "")
				return
			}
			ranch.Quit()
		},
	},
	{
		name:  "toggle-tools",
		chord: keyChord{code: ranch.KeyO, mods: ranch.ModCtrl},
		run: func(a *App) {
			tuistate.View.Update(func(s *tuistate.ViewState) { s.ToolsExpanded = !s.ToolsExpanded })
			a.revalidateIfOverflowing()
		},
	},
	{
		name:  "toggle-reasoning",
		chord: keyChord{code: ranch.KeyT, mods: ranch.ModCtrl},
		run: func(a *App) {
			tuistate.View.Update(func(s *tuistate.ViewState) { s.ShowReasoning = !s.ShowReasoning })
			a.revalidateIfOverflowing()
		},
	},
}

// revalidateIfOverflowing rebuilds the scope tree only when the transcript is
// scrolled, because toggling tools or reasoning changes row heights and only
// then can the scroll offset go stale. When the content fits, the store update
// alone redraws the rows.
func (a *App) revalidateIfOverflowing() {
	if a.Threads.Overflows() {
		ranch.Revalidate()
	}
}

// handleKey is the app's key dispatch, installed as the composer's OnKey. Keys
// no binding claims fall through to the composer's own editing.
func (a *App) handleKey(key ranch.Key) bool {
	if key.Kind == ranch.KeyRelease {
		return false
	}
	// An Esc repeat must never reach any Esc binding: the press already ran
	// the binding for the scope open at press time, and re-checking `when`
	// after that binding closed a pane would fall through to turn-cancel.
	if key.Kind == ranch.KeyRepeat && key.Code == ranch.KeyEsc {
		return true
	}
	if key.Code == ranch.KeyEsc {
		if v := tuistate.View.Get(); v.PaneClosedMs != 0 && time.Now().UnixMilli()-v.PaneClosedMs < escGracePeriod.Milliseconds() {
			return true
		}
	}
	for _, b := range keybinds {
		if !b.chord.matches(key) {
			continue
		}
		if b.when != nil && !b.when(a) {
			continue
		}
		// A held key repeats its press; swallow the repeats for a binding
		// whose action must run once, so they never fall through to editing.
		if key.Kind == ranch.KeyRepeat && !b.repeat {
			return true
		}
		b.run(a)
		return true
	}
	return false
}
