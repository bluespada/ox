package app

import (
	"os"
	"path/filepath"
	goruntime "runtime"
	"time"

	"github.com/bluespada/ox/internal/core/skills"
	"github.com/bluespada/ox/internal/core/system_prompt"
)

func (a *App) buildSystemPrompt(selected *selection) (string, error) {
	global, err := system_prompt.LoadGlobalInstructions(a.home)
	if err != nil {
		return "", err
	}
	project, err := system_prompt.LoadProjectInstructions(a.cwd)
	if err != nil {
		return "", err
	}
	var list []skills.Skill
	if !a.opts.NoSkills {
		registry := skills.New()
		registry.Load(skills.Dirs(a.home, a.cwd)...)
		list = registry.Invocable()
	}
	return system_prompt.Build(&system_prompt.Input{
		Tools: []system_prompt.Tool{system_prompt.CodemodeTool()},
		Environment: system_prompt.Environment{
			CWD:      a.cwd,
			OS:       goruntime.GOOS + " (" + goruntime.GOARCH + ")",
			Shell:    a.shellName(),
			Provider: selected.providerID,
			Model:    selected.modelID,
			Effort:   a.effort(),
			Date:     a.now().Format("2006-01-02"),
			GitRoot:  skills.GitRoot(a.cwd),
		},
		GlobalContext:  global,
		ProjectContext: project,
		Skills:         list,
	}), nil
}

func (a *App) shellName() string {
	lookup := a.lookupEnv
	if lookup == nil {
		lookup = os.LookupEnv
	}
	value, _ := lookup("SHELL")
	if value == "" {
		return "sh"
	}
	return filepath.Base(value)
}

func (a *App) now() time.Time {
	if a.nowFunc != nil {
		return a.nowFunc()
	}
	return time.Now()
}

func (a *App) effort() string {
	if a.opts.Effort != "" {
		return a.opts.Effort
	}
	if snapshot := a.currentSnapshot(); snapshot != nil && snapshot.Settings != nil {
		return snapshot.Settings.DefaultEffort
	}
	return ""
}
