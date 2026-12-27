package tui

import (
	"strings"

	"github.com/bluespada/ranch"

	"github.com/bluespada/ox/internal/tui/commands"
	"github.com/bluespada/ox/internal/tui/components/completion"
	"github.com/bluespada/ox/internal/tui/components/statusline"
)

// newCompletionRegistry builds the sigil sources. Only /command has a real
// source so far; @mention, $skill, and #channel are stubs until their data is
// wired from the server.
func newCompletionRegistry() *completion.Registry {
	return completion.NewRegistry(
		commands.Source(),
		completion.NewFunc(completion.SigilMention, nil),
		completion.NewFunc(completion.SigilSkill, nil),
		completion.NewFunc(completion.SigilChannel, nil),
	)
}

// queryCompletions refreshes the menu for the draft token under the caret.
func (a *App) queryCompletions(draft string, cursor ranch.InputCursor) {
	query, ok := completion.Detect(draft, cursor)
	if !ok {
		a.closeCompletions()
		return
	}
	items := a.completions.Complete(query)
	if len(items) == 0 {
		a.closeCompletions()
		return
	}
	a.openCompletions(query, items)
}

// openCompletions shows the candidates and hands the footer to the picker's
// hint row in place of the status line.
func (a *App) openCompletions(query completion.Query, items []completion.Item) {
	a.shell.Completions.Open(query, items)
	statusline.SetOverlay(commands.Hints())
}

// closeCompletions hides the picker and gives the footer back to the status
// line.
func (a *App) closeCompletions() {
	a.shell.Completions.Close()
	statusline.ClearOverlay()
}

// handleCompletionKey consumes the keys that drive an open menu: Up and Down
// move the selection, Tab completes it into the prompt, Enter runs the selected
// command, and Esc closes it. Any other key goes to the Input.
func (a *App) handleCompletionKey(key ranch.Key) bool {
	if key.Kind == ranch.KeyRelease {
		return false
	}
	if _, ok := a.shell.Completions.Selected(); !ok {
		return false
	}
	switch key.Code {
	case ranch.KeyUp:
		a.shell.Completions.Move(-1)
		return true
	case ranch.KeyDown:
		a.shell.Completions.Move(1)
		return true
	case ranch.KeyTab:
		a.acceptCompletion()
		return true
	case ranch.KeyEnter:
		a.runCompletion()
		return true
	case ranch.KeyEsc:
		a.closeCompletions()
		return true
	}
	return false
}

// acceptCompletion replaces the active token with the selected value and
// leaves a space after it, moving over an existing space instead of doubling
// it, so the menu stays closed until another sigil is typed.
func (a *App) acceptCompletion() {
	item, ok := a.shell.Completions.Selected()
	if !ok {
		return
	}
	query := a.shell.Completions.Query()
	draft := a.Composer.Draft()
	end, text := query.End, item.Value+" "
	if end < len(draft) && draft[end] == ' ' {
		end++
	}
	a.Composer.Replace(query.Start, end, text)
	a.closeCompletions()
}

// runCompletion replaces the active token with the selected command and runs it
// right away, clearing the prompt, so the selected command needs one Enter.
func (a *App) runCompletion() {
	item, ok := a.shell.Completions.Selected()
	if !ok {
		return
	}
	query := a.shell.Completions.Query()
	if query.Sigil != completion.SigilCommand {
		a.acceptCompletion()
		return
	}
	draft := a.Composer.Draft()
	text := strings.TrimSpace(draft[:query.Start] + item.Value + draft[query.End:])
	a.Composer.Replace(0, len(draft), "")
	a.closeCompletions()
	if invocation, ok := commands.Lookup(text); ok {
		a.execCommand(invocation.Command.Topic, invocation.Args)
	}
}
