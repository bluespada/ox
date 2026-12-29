package app

import (
	"path/filepath"
	"runtime"
	"time"

	"github.com/bluespada/ox/internal/config"
	"github.com/bluespada/ox/internal/core/skills"
	"github.com/bluespada/ox/internal/core/system_prompt"
	oxruntime "github.com/bluespada/ox/internal/runtime"
	"github.com/bluespada/ox/internal/util/resolve"
)

// promptSnapshot holds the disk-derived prompt inputs for one agent. It is
// built off the turn path and reused by every turn until /reload or /cwd
// swaps the pointer.
type promptSnapshot struct {
	cwd      string
	global   []system_prompt.File
	project  []system_prompt.File
	skills   []skills.Skill
	registry *skills.Registry
}

// userHome resolves the home directory that holds global instructions and
// skills, or "" when it cannot be resolved.
func userHome() string {
	resolver, err := resolve.Default()
	if err != nil {
		return ""
	}
	return resolver.HomeDir()
}

func buildPromptSnapshot(home, cwd string) (*promptSnapshot, error) {
	registry := skills.New()
	registry.Load(skills.Dirs(home, cwd)...)
	registry.Warm()
	global, err := system_prompt.LoadGlobalInstructions(home)
	if err != nil {
		return nil, err
	}
	project, err := system_prompt.LoadProjectInstructions(cwd)
	if err != nil {
		return nil, err
	}
	return &promptSnapshot{
		cwd:      cwd,
		global:   global,
		project:  project,
		skills:   registry.Invocable(),
		registry: registry,
	}, nil
}

// build renders the system prompt for the selected model and current time.
func (s *promptSnapshot) build(sel *config.Selection, shell string, now time.Time) string {
	search := oxruntime.ToolsSearchFunctionDefinition()
	input := &system_prompt.Input{
		Tools: []system_prompt.ModelTool{system_prompt.CodemodeModelTool()},
		Functions: []system_prompt.FunctionCall{{
			Name:        search.Name,
			Call:        oxruntime.FunctionSignature(&search),
			Description: search.Description,
			Example:     `const hits = await tools_search("read file");`,
		}},
		Environment: system_prompt.Environment{
			CWD:      s.cwd,
			OS:       runtime.GOOS + " (" + runtime.GOARCH + ")",
			Shell:    filepath.Base(shell),
			Provider: sel.ProviderID,
			Model:    sel.ModelID,
			Date:     now.Format("2006-01-02"),
			GitRoot:  skills.GitRoot(s.cwd),
		},
		GlobalContext:  s.global,
		ProjectContext: s.project,
		Skills:         s.skills,
	}
	return system_prompt.Build(input)
}
