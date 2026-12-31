package system_prompt

import (
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"github.com/bluespada/ox/internal/config"
	"github.com/bluespada/ox/internal/core/skills"
	oxruntime "github.com/bluespada/ox/internal/runtime"
	"github.com/bluespada/ox/internal/util/resolve"
)

// Snapshot holds the disk-derived prompt inputs for one agent. It is built
// off the turn path and reused by every turn until /reload or /cwd swaps the
// pointer. The three loads are independent, so BuildSnapshot runs them in
// parallel.
type Snapshot struct {
	CWD      string
	Global   []File
	Project  []File
	Skills   []skills.Skill
	Registry *skills.Registry
}

// UserHome resolves the home directory that holds global instructions and
// skills, or "" when it cannot be resolved.
func UserHome() string {
	resolver, err := resolve.Default()
	if err != nil {
		return ""
	}
	return resolver.HomeDir()
}

// BuildSnapshot loads the skills registry, the global instructions, and the
// project instructions for cwd.
func BuildSnapshot(home, cwd string) (*Snapshot, error) {
	var (
		wg        sync.WaitGroup
		registry  = skills.New()
		global    []File
		project   []File
		globalErr error
		projErr   error
	)
	wg.Add(1)
	go func() {
		defer wg.Done()
		registry.Load(skills.Dirs(home, cwd)...)
		registry.Warm()
	}()
	wg.Add(1)
	go func() {
		defer wg.Done()
		global, globalErr = LoadGlobalInstructions(home)
	}()
	wg.Add(1)
	go func() {
		defer wg.Done()
		project, projErr = LoadProjectInstructions(cwd)
	}()
	wg.Wait()
	if globalErr != nil {
		return nil, globalErr
	}
	if projErr != nil {
		return nil, projErr
	}
	return &Snapshot{
		CWD:      cwd,
		Global:   global,
		Project:  project,
		Skills:   registry.Invocable(),
		Registry: registry,
	}, nil
}

// Build renders the system prompt for the selected model and current time.
func (s *Snapshot) Build(sel *config.Selection, shell string, now time.Time) string {
	search := oxruntime.ToolsSearchFunctionDefinition()
	input := &Input{
		Tools: []ModelTool{CodemodeModelTool()},
		Functions: []FunctionCall{{
			Name:        search.Name,
			Call:        oxruntime.FunctionSignature(&search),
			Description: search.Description,
			Example:     `const hits = await tools_search("read file");`,
		}},
		Environment: Environment{
			CWD:      s.CWD,
			OS:       runtime.GOOS + " (" + runtime.GOARCH + ")",
			Shell:    filepath.Base(shell),
			Provider: sel.ProviderID,
			Model:    sel.ModelID,
			Date:     now.Format("2006-01-02"),
			GitRoot:  skills.GitRoot(s.CWD),
		},
		GlobalContext:  s.Global,
		ProjectContext: s.Project,
		Skills:         s.Skills,
	}
	return Build(input)
}
