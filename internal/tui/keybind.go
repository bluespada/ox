package tui

import (
	"slices"
	"time"

	"github.com/bluespada/ranch"

	tuistate "github.com/bluespada/ox/internal/tui/state"
)

// keyScope names one layer of the keyboard. Scopes stack like react-hotkeys'
// scopes or DOM bubbling from the focused element up: the innermost active scope
// answers a key first, then the next one out, with the global scope last.
type keyScope uint8

const (
	scopeGlobal keyScope = iota
	scopeCompletion
	scopeResume
	scopeMCP
)

// scopeRule says when a scope is active and whether it owns the keyboard while
// it is. A modal scope is the whole active stack, so a key its own keymap does
// not bind is swallowed instead of reaching the input behind the pane. A popup
// scope lets unbound keys fall through to the global scope, because the focused
// composer keeps the keyboard while the completion menu is open, the way an
// ARIA combobox keeps focus on its input.
type scopeRule struct {
	scope keyScope
	open  func(a *App) bool
	modal bool
}

// scopeRules is ordered innermost first, so a key is offered to the narrowest
// scope open before any wider one.
var scopeRules = []scopeRule{
	{scope: scopeMCP, open: mcpPicker, modal: true},
	{scope: scopeResume, open: sessionPicker, modal: true},
	{scope: scopeCompletion, open: completionOpen, modal: false},
}

// activeScopes returns the scope stack for a key press, narrowest first, and
// whether the stack is modal. With no pane open the stack is just global.
func activeScopes(a *App) (stack []keyScope, modal bool) {
	for _, rule := range scopeRules {
		if !rule.open(a) {
			continue
		}
		stack = append(stack, rule.scope)
		if rule.modal {
			return stack, true
		}
		break
	}
	return append(stack, scopeGlobal), false
}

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

// keybind is one entry of the registry. scope says which scope must be active
// for the binding to fire, and when gates it on state inside that scope, the
// way a react-hotkeys binding carries its scope and its enabled predicate.
type keybind struct {
	name  string
	scope keyScope
	chord keyChord
	when  func(a *App) bool
	run   func(a *App)
	// repeat allows key-repeat events, for bindings whose action is a move.
	// A held key repeats its press, so a destructive or toggling binding
	// that ran on the first press must not run again on every repeat.
	repeat bool
}

// keybindRegistry is the whole keymap: one table, every binding tagged with the
// scope it belongs to. Registry order is priority, with narrower scopes
// declared first, so a binding never restates another scope's predicate.
type keybindRegistry []keybind

// lookup returns the first binding whose scope is in the active stack, whose
// chord matches key, and whose when passes.
func (r keybindRegistry) lookup(a *App, scopes []keyScope, key ranch.Key) (keybind, bool) {
	for _, b := range r {
		if !slices.Contains(scopes, b.scope) || !b.chord.matches(key) {
			continue
		}
		if b.when != nil && !b.when(a) {
			continue
		}
		return b, true
	}
	return keybind{}, false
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

// paneOpen reports whether an overlay pane owns the keyboard.
func paneOpen(a *App) bool {
	return sessionPicker(a) || mcpPicker(a) || completionOpen(a)
}

// escGracePeriod bounds how long after an Esc changed overlay state a further
// Esc is treated as the same physical press delivered twice. A terminal
// without the Kitty protocol reports a held Esc as repeated presses, not
// KeyRepeat, and two bare ESC bytes in one read decode as two presses. That
// duplicate arrives with the first event, within microseconds, so the window
// only needs to cover a single read. It stays far below the fastest a person
// can press Esc twice, so popping two levels on purpose still works.
const escGracePeriod = 60 * time.Millisecond

// escSwallowed reports whether this Esc is inside the grace window after an
// Esc changed overlay state, so it is the same press and must be dropped.
func (a *App) escSwallowed() bool {
	return !a.escClosedAt.IsZero() && time.Since(a.escClosedAt) < escGracePeriod
}

// escClosed records that the Esc being dispatched changed overlay state. Only
// an Esc press arms the grace window: closing a pane or moving a page from Tab,
// Enter, typing or a click must not, or the next Esc the user presses on
// purpose is swallowed.
func (a *App) escClosed() {
	a.escClosedAt = time.Now()
}

// handleKey is the app key dispatch, installed as the composer OnKey. Keys no
// binding claims fall through to the composer own editing.
//
// The scope stack is resolved once per key and the registry answers from it, so
// the Esc that closes a pane is answered by that pane and no global binding can
// also fire for it.
//
// One Esc press can reach here as two events: a terminal without the Kitty
// protocol sends a held key as repeated presses, and a lone ESC byte followed
// closely by another decodes as two presses. The grace window drops the second
// event of a press that already changed overlay state, so one press pops one
// level and never reaches the cancel binding. Any other key ends the window:
// it means the user moved on to a new press.
func (a *App) handleKey(key ranch.Key) bool {
	if key.Kind == ranch.KeyRelease {
		return false
	}
	if key.Code != ranch.KeyEsc {
		a.escClosedAt = time.Time{}
	}
	// An Esc repeat must never reach any Esc binding: the press already ran
	// the binding for the scope open at press time, and re-checking when
	// after that binding closed a pane would fall through to turn-cancel.
	if key.Kind == ranch.KeyRepeat && key.Code == ranch.KeyEsc {
		return true
	}
	if key.Code == ranch.KeyEsc && a.escSwallowed() {
		return true
	}
	scopes, modal := activeScopes(a)
	if b, ok := keybinds.lookup(a, scopes, key); ok {
		if key.Kind == ranch.KeyRepeat && !b.repeat {
			return true
		}
		b.run(a)
		if key.Code == ranch.KeyEsc {
			a.escClosed()
		}
		return true
	}
	return modal
}

// keybinds is the whole keymap, narrower scopes first.
var keybinds = keybindRegistry{
	// /mcp picker: a modal, so every key belongs to it while it is open.
	{name: "mcp-up", scope: scopeMCP, chord: keyChord{code: ranch.KeyUp}, repeat: true, run: func(a *App) { a.moveMCP(-1) }},
	{name: "mcp-down", scope: scopeMCP, chord: keyChord{code: ranch.KeyDown}, repeat: true, run: func(a *App) { a.moveMCP(1) }},
	{name: "mcp-accept", scope: scopeMCP, chord: keyChord{code: ranch.KeyEnter}, run: func(a *App) { a.acceptMCP() }},
	{name: "mcp-close", scope: scopeMCP, chord: keyChord{code: ranch.KeyEsc}, run: func(a *App) { a.backMCP() }},
	// /resume picker: a modal, complete for the pane.
	{name: "resume-up", scope: scopeResume, chord: keyChord{code: ranch.KeyUp}, repeat: true, run: func(a *App) { a.moveResume(-1) }},
	{name: "resume-down", scope: scopeResume, chord: keyChord{code: ranch.KeyDown}, repeat: true, run: func(a *App) { a.moveResume(1) }},
	{name: "resume-scope", scope: scopeResume, chord: keyChord{code: ranch.KeyTab}, run: func(a *App) { a.switchResumeTab(1 - tuistate.Sessions.Get().Tab) }},
	{name: "resume-accept", scope: scopeResume, chord: keyChord{code: ranch.KeyEnter}, run: func(a *App) { a.resumeSelected() }},
	{name: "resume-close", scope: scopeResume, chord: keyChord{code: ranch.KeyEsc}, run: func(a *App) { a.closeResume() }},
	// completion popup: shares the keyboard with the focused composer, so its
	// unbound keys keep flowing to the input and the global bindings.
	{name: "completion-up", scope: scopeCompletion, chord: keyChord{code: ranch.KeyUp}, repeat: true, run: func(a *App) { a.shell.Completions.Move(-1) }},
	{name: "completion-down", scope: scopeCompletion, chord: keyChord{code: ranch.KeyDown}, repeat: true, run: func(a *App) { a.shell.Completions.Move(1) }},
	{name: "completion-accept", scope: scopeCompletion, chord: keyChord{code: ranch.KeyTab}, run: func(a *App) { a.acceptCompletion() }},
	{name: "completion-run", scope: scopeCompletion, chord: keyChord{code: ranch.KeyEnter}, run: func(a *App) { a.runCompletion() }},
	{name: "completion-close", scope: scopeCompletion, chord: keyChord{code: ranch.KeyEsc}, run: func(a *App) { a.closeCompletions() }},
	// global: runs only when no modal pane owns the keyboard.
	{
		name:  "turn-cancel",
		scope: scopeGlobal,
		chord: keyChord{code: ranch.KeyEsc},
		when:  func(a *App) bool { return tuistate.Indicator.Get().Active },
		run:   func(a *App) { a.cancelTurn() },
	},
	{
		name:  "queue-drain",
		scope: scopeGlobal,
		chord: keyChord{code: ranch.KeyDown, mods: ranch.ModCtrl},
		when:  func(a *App) bool { return len(tuistate.Queue.Get().Items) > 0 },
		run:   func(a *App) { a.drainQueue() },
	},
	{
		name:  "interrupt",
		scope: scopeGlobal,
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
		scope: scopeGlobal,
		chord: keyChord{code: ranch.KeyO, mods: ranch.ModCtrl},
		run: func(a *App) {
			tuistate.View.Update(func(s *tuistate.ViewState) { s.ToolsExpanded = !s.ToolsExpanded })
			a.revalidateIfOverflowing()
		},
	},
	{
		name:  "paste-image",
		scope: scopeGlobal,
		chord: keyChord{code: ranch.KeyV, mods: ranch.ModCtrl},
		run:   func(a *App) { a.pasteClipboardImage() },
	},
	{
		name:  "toggle-reasoning",
		scope: scopeGlobal,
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
