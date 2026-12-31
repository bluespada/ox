package resolve

import (
	"fmt"
	"os"
	"path/filepath"
)

const (
	appDirName       = ".ox"
	agentsDirName    = ".agents"
	settingsFileName = "settings.json"
	modelsFileName   = "models.json"
	authFileName     = "auth.json"
	mcpFileName      = "mcp.json"
	sessionsDirName  = "sessions"
)

// ResourceDirs lists the resource roots for base: .agents then .ox, mirroring
// skills.Dirs so shared resources (.agents) resolve everywhere.
func ResourceDirs(base string) []string {
	if base == "" {
		return nil
	}
	return []string{
		filepath.Join(base, agentsDirName),
		filepath.Join(base, appDirName),
	}
}

// GitRoot returns the nearest ancestor of cwd containing .git, or "".
func GitRoot(cwd string) string {
	if cwd == "" {
		return ""
	}
	abs, err := filepath.Abs(cwd)
	if err != nil {
		return ""
	}
	for dir := abs; ; dir = filepath.Dir(dir) {
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			return dir
		}
		if parent := filepath.Dir(dir); parent == dir {
			return ""
		}
	}
}

// ProjectRoot returns GitRoot(cwd) or cwd when outside a repository.
func ProjectRoot(cwd string) string {
	if root := GitRoot(cwd); root != "" {
		return root
	}
	if cwd == "" {
		return ""
	}
	abs, err := filepath.Abs(cwd)
	if err != nil {
		return cwd
	}
	return abs
}

// ResourceBases returns the deduplicated bases for layered resources: home,
// then project root, then cwd.
func ResourceBases(home, cwd string) []string {
	var bases []string
	seen := map[string]bool{}
	add := func(base string) {
		if base != "" && !seen[base] {
			seen[base] = true
			bases = append(bases, base)
		}
	}
	if home != "" {
		abs, err := filepath.Abs(home)
		if err == nil {
			add(abs)
		} else {
			add(home)
		}
	}
	if cwd != "" {
		seenBase := map[string]bool{}
		for _, base := range []string{ProjectRoot(cwd), cwd} {
			abs, err := filepath.Abs(base)
			if err != nil {
				abs = base
			}
			if !seenBase[abs] {
				seenBase[abs] = true
				add(abs)
			}
		}
	}
	return bases
}

type Resolver struct {
	home string
}

func New(home string) (Resolver, error) {
	if home == "" {
		resolved, err := os.UserHomeDir()
		if err != nil {
			return Resolver{}, fmt.Errorf("resolve: home directory: %w", err)
		}
		home = resolved
	}
	abs, err := filepath.Abs(home)
	if err != nil {
		return Resolver{}, fmt.Errorf("resolve: home directory: %w", err)
	}
	return Resolver{home: abs}, nil
}

func Default() (Resolver, error) { return New("") }

func (r Resolver) HomeDir() string { return r.home }

func (r Resolver) AppDir() string { return filepath.Join(r.home, appDirName) }

func (r Resolver) SettingsFile() string { return filepath.Join(r.AppDir(), settingsFileName) }

func (r Resolver) ModelsFile() string { return filepath.Join(r.AppDir(), modelsFileName) }

func (r Resolver) AuthFile() string { return filepath.Join(r.AppDir(), authFileName) }

func (r Resolver) MCPFile() string { return filepath.Join(r.AppDir(), mcpFileName) }

// AgentsMCPFile is ~/.agents/mcp.json, the shared global layer.
func (r Resolver) AgentsMCPFile() string {
	return filepath.Join(r.home, agentsDirName, mcpFileName)
}

func (r Resolver) SessionsDir() string { return filepath.Join(r.AppDir(), sessionsDirName) }

func ProjectAppDir(cwd string) (string, error) {
	if cwd == "" {
		return "", fmt.Errorf("resolve: working directory is required")
	}
	abs, err := filepath.Abs(cwd)
	if err != nil {
		return "", fmt.Errorf("resolve: project directory: %w", err)
	}
	return filepath.Join(abs, appDirName), nil
}

func ProjectSettingsFile(cwd string) (string, error) {
	dir, err := ProjectAppDir(cwd)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, settingsFileName), nil
}

func ProjectMCPFile(cwd string) (string, error) {
	dir, err := ProjectAppDir(cwd)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, mcpFileName), nil
}

// ProjectAgentsMCPFile is <cwd>/.agents/mcp.json.
func ProjectAgentsMCPFile(cwd string) (string, error) {
	if cwd == "" {
		return "", fmt.Errorf("resolve: working directory is required")
	}
	abs, err := filepath.Abs(cwd)
	if err != nil {
		return "", fmt.Errorf("resolve: project directory: %w", err)
	}
	return filepath.Join(abs, agentsDirName, mcpFileName), nil
}

func ProjectModelsFile(cwd string) (string, error) {
	dir, err := ProjectAppDir(cwd)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, modelsFileName), nil
}
