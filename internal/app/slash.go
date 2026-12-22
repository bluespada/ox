package app

import (
	"fmt"
	"strings"

	"github.com/bluespada/ranch"

	"github.com/bluespada/ox/internal/tui/state"
)

// slashCommand is one composer command. Run replaces starting a turn: the
// prompt is not sent to the model and no transcript entry is recorded for the
// typed line itself.
type slashCommand struct {
	Name        string
	Description string
	Run         func(c *turnController, args string)
}

// slashCommands lists every command the composer completes and submits run.
// Completion and dispatch read this one list, so a command cannot be offered
// without working. It is a function because help lists the same table.
func slashCommands() []slashCommand {
	return []slashCommand{
		{Name: "help", Description: "Show the keys and commands", Run: cmdHelp},
		{Name: "clear", Description: "Clear the transcript", Run: cmdClear},
		{Name: "quit", Description: "Leave ox", Run: cmdQuit},
	}
}

// dispatch runs the slash command in prompt and reports whether it did. An
// unknown /word is not a command, so it is sent to the model as typed.
func (c *turnController) dispatch(prompt string) bool {
	name, args, _ := strings.Cut(strings.TrimPrefix(prompt, "/"), " ")
	for _, cmd := range slashCommands() {
		if cmd.Name != name {
			continue
		}
		state.SetDraft(c.store, "")
		state.SetCursor(c.store, ranch.InputCursor{})
		cmd.Run(c, strings.TrimSpace(args))
		return true
	}
	return false
}

func cmdHelp(c *turnController, _ string) {
	cmds := slashCommands()
	lines := make([]string, 0, len(cmds)+1)
	lines = append(lines, "Commands:")
	for _, cmd := range cmds {
		lines = append(lines, fmt.Sprintf("  /%s — %s", cmd.Name, cmd.Description))
	}
	lines = append(lines, "Keys: enter send · shift+enter newline · tab complete · ctrl+down flush queue · esc cancel · ctrl+c clear or quit")
	state.Note(c.store, strings.Join(lines, "\n"))
}

func cmdClear(c *turnController, _ string) {
	c.mu.Lock()
	busy := c.busy
	c.mu.Unlock()
	if busy {
		state.Note(c.store, "cannot clear the transcript while a turn runs; press esc first")
		return
	}
	state.ClearTranscript(c.store)
}

func cmdQuit(c *turnController, _ string) {
	c.app.requestQuit()
}

// requestQuit stops the screen loop. The hook is nil outside a running screen,
// where quitting has nothing to stop.
func (a *App) requestQuit() {
	if a.quit != nil {
		a.quit()
	}
}
