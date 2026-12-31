package runtime

import (
	"github.com/bluespada/ox/internal/config"
	skillscore "github.com/bluespada/ox/internal/core/skills"
	"github.com/bluespada/ox/internal/tools"
	"github.com/bluespada/ox/internal/tools/edit"
	"github.com/bluespada/ox/internal/tools/find"
	"github.com/bluespada/ox/internal/tools/grep"
	"github.com/bluespada/ox/internal/tools/read"
	"github.com/bluespada/ox/internal/tools/shell"
	"github.com/bluespada/ox/internal/tools/skills"
	"github.com/bluespada/ox/internal/tools/write"
)

// DefaultFunctions builds the built-in tool catalog for cwd: shell, read,
// write, edit, find, grep, and — when registry is non-nil — the skills search/read tools.
func DefaultFunctions(cwd string, registry *skillscore.Registry) []tools.Function {
	var list []tools.Function
	list = append(list, shell.New(cwd, config.DefaultShell())...)
	list = append(list, read.New(cwd)...)
	list = append(list, write.New(cwd)...)
	list = append(list, edit.New(cwd)...)
	list = append(list, find.New(cwd)...)
	list = append(list, grep.New(cwd)...)
	if registry != nil {
		list = append(list, skills.New(registry)...)
	}
	return list
}
