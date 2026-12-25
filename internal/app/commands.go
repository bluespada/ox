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
		Args:     a.screenArgs(),
	}
}

// screenArgs returns the argument values a slash command completes. The
// prefix filter is applied by the caller, so the source returns every value
// for the command and nothing for an unknown one.
func (a *App) screenArgs() func(command, prefix string) []complete.Completion {
	return func(command, _ string) []complete.Completion {
		switch command {
		case "model":
			return argumentValues(a.modelRefs(), "Model")
		case "effort":
			levels := effortLevels
			if selected, err := a.selectCurrentModel(); err == nil {
				levels = a.modelEfforts(&selected)
			}
			return argumentValues(levels, "Effort")
		}
		return nil
	}
}

// argumentValues wraps argument values as menu items. A value completes bare,
// because an argument token carries no trigger.
func argumentValues(values []string, category string) []complete.Completion {
	out := make([]complete.Completion, 0, len(values))
	for _, value := range values {
		out = append(out, complete.Completion{Value: value, Label: value, Category: category})
	}
	return out
}
