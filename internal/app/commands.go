package app

import (
	"github.com/bluespada/ox/internal/tui/complete"
	"github.com/bluespada/ox/internal/tui/state"
)

// screenCommands lists the slash commands the screen composer completes,
// built from the commands dispatch runs so the menu never offers a dead one.
func screenCommands() []state.Completion {
	cmds := slashCommands()
	out := make([]state.Completion, 0, len(cmds))
	for _, cmd := range cmds {
		out = append(out, state.Completion{Value: cmd.Name, Label: cmd.Name, Description: cmd.Description})
	}
	return out
}

// screenSources builds the completion sources for one screen: the slash
// commands, the invocable skills, and the workspace files.
func (a *App) screenSources() complete.Sources {
	var skills []state.Completion
	for _, skill := range a.skillRegistry().Invocable() {
		skills = append(skills, state.Completion{
			Value:       skill.Name,
			Label:       "$" + skill.Name,
			Description: skill.Description,
		})
	}
	return complete.Sources{
		Commands: screenCommands(),
		Skills:   skills,
		Files:    complete.FileLister(a.cwd),
	}
}
