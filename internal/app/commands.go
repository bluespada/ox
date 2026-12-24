package app

import (
	"github.com/bluespada/ox/internal/tui/complete"
	"github.com/bluespada/ox/internal/tui/state"
)

// screenCommands lists the slash commands the screen composer completes,
// built from the dispatcher's registry so the menu never offers a dead one.
func (a *App) screenCommands() []state.Completion {
	return a.commandRegistry().Completions()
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
			Category:    "Skill",
		})
	}
	return complete.Sources{
		Commands: a.screenCommands(),
		Skills:   skills,
		Files:    complete.FileLister(a.cwd),
	}
}
