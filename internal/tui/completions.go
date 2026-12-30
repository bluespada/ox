package tui

import (
	"strings"

	"github.com/bluespada/ranch"

	"github.com/bluespada/ox/internal/protocol"
	"github.com/bluespada/ox/internal/tui/commands"
	"github.com/bluespada/ox/internal/tui/components/completion"
	"github.com/bluespada/ox/internal/tui/components/statusline"
	tuistate "github.com/bluespada/ox/internal/tui/state"
)

// newCompletionRegistry builds the sigil sources. /command is local, $skill
// reads the per-agent skills cache filled from the server's Skills RPC, @mention
// asks the server to fuzzy-search workspace paths through the Mentions RPC, and
// #channel is a stub until its data is wired.
func newCompletionRegistry(skills *ranch.Store[[]completion.Item], mentions *ranch.Store[mentionState], models *ranch.Store[[]protocol.ModelInfo], efforts *ranch.Store[effortState]) *completion.Registry {
	return completion.NewRegistry(
		commands.Source(),
		mentionSource(mentions),
		skillSource(skills),
		modelArgSource(models, efforts),
		completion.NewFunc(completion.SigilChannel, nil),
	)
}

// queryCompletions refreshes the menu for the draft token under the caret.
func (a *App) queryCompletions(draft string, cursor ranch.InputCursor) {
	query, ok := completion.Detect(draft, cursor)
	if !ok {
		a.clearMentions()
		a.closeCompletions()
		return
	}
	if query.Sigil == completion.SigilMention {
		a.requestMentions(query.Text)
	} else {
		a.clearMentions()
	}
	if query.Sigil == completion.SigilArg && query.Command == "/effort" {
		a.requestEfforts()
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
	statusline.SetOverlay(completionHints(query))
}

// completionHints returns the footer hints for the open picker. Slash
// commands run on Enter, while the other sigils only insert the token, so
// their footer has no run hint.
func completionHints(query completion.Query) ranch.Element {
	if query.Sigil == completion.SigilCommand {
		return commands.Hints()
	}
	if query.Sigil == completion.SigilArg {
		return commands.ArgHints()
	}
	return commands.HintRow(
		commands.Hint{Icon: "↕", Label: "move", Width: 1},
		commands.Hint{Icon: "⇥", Label: "complete", Width: 2},
	)
}

// closeCompletions hides the picker and gives the footer back to the status
// line.
func (a *App) closeCompletions() {
	a.shell.Completions.Close()
	statusline.ClearOverlay()
}

// handleCompletionKey consumes the keys that drive an open menu: Up and Down
// move the selection, Tab completes it into the prompt, Enter runs the selected
// command, and Esc closes it. Ctrl+O toggles expanded tool rows and Ctrl+T
// toggles the settled reasoning text. Any other key goes to the Input.
func (a *App) handleCompletionKey(key ranch.Key) bool {
	if key.Kind == ranch.KeyRelease {
		return false
	}
	if key.Mods.Contains(ranch.ModCtrl) {
		switch key.Code {
		case ranch.KeyO:
			tuistate.View.Update(func(s *tuistate.ViewState) { s.ToolsExpanded = !s.ToolsExpanded })
			ranch.Revalidate()
			return true
		case ranch.KeyT:
			tuistate.View.Update(func(s *tuistate.ViewState) { s.ShowReasoning = !s.ShowReasoning })
			ranch.Revalidate()
			return true
		case ranch.KeyDown:
			if len(tuistate.Queue.Get().Items) == 0 {
				return false
			}
			a.drainQueue()
			return true
		}
	}
	if _, ok := a.shell.Completions.Selected(); !ok {
		// With the menu closed, Esc stops a running turn.
		if key.Code == ranch.KeyEsc && tuistate.Indicator.Get().Active {
			a.cancelTurn()
			return true
		}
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
// it, so the menu stays closed until another sigil is typed. A folder value
// ends in "/" and opens the listing of that folder, so it stays glued to the
// caret and the menu stays open for the next level.
func (a *App) acceptCompletion() {
	item, ok := a.shell.Completions.Selected()
	if !ok {
		return
	}
	query := a.shell.Completions.Query()
	draft := a.Composer.Draft()
	end, text := query.End, item.Value+" "
	folder := strings.HasSuffix(item.Value, "/")
	if folder {
		text = item.Value
	}
	if end < len(draft) && draft[end] == ' ' {
		end++
	}
	a.Composer.Replace(query.Start, end, text)
	if !folder {
		a.closeCompletions()
	}
}

// runCompletion replaces the active token with the selected command and runs it
// right away, clearing the prompt, so the selected command needs one Enter.
func (a *App) runCompletion() {
	item, ok := a.shell.Completions.Selected()
	if !ok {
		return
	}
	query := a.shell.Completions.Query()
	if query.Sigil == completion.SigilArg {
		a.acceptCompletion()
		return
	}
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
