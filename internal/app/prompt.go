package app

import (
	"os"
	"path/filepath"
	goruntime "runtime"
	"time"

	"github.com/bluespada/ox/internal/config"
	"github.com/bluespada/ox/internal/core/skills"
	"github.com/bluespada/ox/internal/core/system_prompt"
	"github.com/bluespada/ox/internal/runtime"
)

func (a *App) buildSystemPrompt(selected *selection, skillRegistry *skills.Registry) (string, error) {
	global, err := system_prompt.LoadGlobalInstructions(a.home)
	if err != nil {
		return "", err
	}
	project, err := system_prompt.LoadProjectInstructions(a.cwd)
	if err != nil {
		return "", err
	}
	var skillList []skills.Skill
	if skillRegistry != nil {
		skillList = skillRegistry.Invocable()
	}
	return system_prompt.Build(&system_prompt.Input{
		Tools:     []system_prompt.Tool{system_prompt.CodemodeTool()},
		Functions: functionCalls(),
		Environment: system_prompt.Environment{
			CWD:      a.cwd,
			OS:       goruntime.GOOS + " (" + goruntime.GOARCH + ")",
			Shell:    a.shellName(),
			Provider: selected.providerID,
			Model:    selected.modelID,
			Date:     a.now().Format("2006-01-02"),
			GitRoot:  skills.GitRoot(a.cwd),
		},
		GlobalContext:  global,
		ProjectContext: project,
		Skills:         skillList,
	}), nil
}

// functionCalls renders the built-in tool discovery entry for the system
// prompt. Other tools are discovered through tools_search instead of being
// listed, so adding many tools does not grow the prompt.
func functionCalls() []system_prompt.FunctionCall {
	definition := runtime.ToolsSearchDefinition()
	return []system_prompt.FunctionCall{{
		Name:        definition.Name,
		Call:        runtime.ToolSignature(definition),
		Description: definition.Description,
	}}
}

// skillRegistry loads the skill registry unless skills are disabled.
func (a *App) skillRegistry() *skills.Registry {
	registry := skills.New()
	if a.opts.NoSkills {
		return registry
	}
	registry.Load(skills.Dirs(a.home, a.cwd)...)
	return registry
}

// shellPath returns the configured shell, else $SHELL, else the platform
// default.
func (a *App) shellPath() string {
	if snapshot := a.currentSnapshot(); snapshot != nil && snapshot.Settings != nil && snapshot.Settings.DefaultShell != "" {
		return snapshot.Settings.DefaultShell
	}
	lookup := a.lookupEnv
	if lookup == nil {
		lookup = os.LookupEnv
	}
	if value, _ := lookup("SHELL"); value != "" {
		return value
	}
	return config.DefaultShell()
}

func (a *App) shellName() string {
	return filepath.Base(a.shellPath())
}

func (a *App) now() time.Time {
	if a.nowFunc != nil {
		return a.nowFunc()
	}
	return time.Now()
}

func (a *App) effort() string { return a.currentSelection().Effort }

// fitEffort maps the selected effort onto the levels selected offers.
func (a *App) fitEffort(selected *selection) string {
	return config.FitEffort(selected.model, a.effort())
}

// modelEfforts returns the effort levels the selected model offers.
func (a *App) modelEfforts(selected *selection) []string {
	return selected.model.ModelEfforts()
}
