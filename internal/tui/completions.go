package tui

import (
	"strings"
	"time"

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
	// The resume picker owns the footer overlay and the list area while it is
	// open; a sigil typed in the draft must not steal them.
	if tuistate.Sessions.Get().Open || tuistate.MCP.Get().Open {
		return
	}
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
	if query.Sigil == completion.SigilArg && query.Command == "/mcp" && len(tuistate.MCP.Get().All) == 0 {
		a.fetchMCP()
	}
	if query.Sigil == completion.SigilSkill && len(a.skills.Get()) == 0 {
		a.refreshSkills(a.sessionID())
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
	tuistate.View.Update(func(s *tuistate.ViewState) { s.PaneOpen = true })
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
	tuistate.View.Update(func(s *tuistate.ViewState) {
		if s.PaneOpen {
			s.PaneClosedMs = time.Now().UnixMilli()
		}
		s.PaneOpen = false
	})
	statusline.ClearOverlay()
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
