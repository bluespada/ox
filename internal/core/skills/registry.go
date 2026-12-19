// Package skills discovers Agent Skills directories and their front matter.
package skills

import (
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const (
	frontMatterBytes = 8000
	descriptionLimit = 500
	skillFileName    = "SKILL.md"
	agentsSkillsDir  = ".agents/skills"
	oxSkillsDir      = ".ox/skills"
)

// Skill is one discovered skill from a SKILL.md file.
type Skill struct {
	Name            string
	Description     string
	Path            string
	ModelInvocation bool
}

// Registry holds discovered skills keyed by name.
type Registry struct {
	byName map[string]Skill
}

// New returns an empty registry.
func New() *Registry {
	return &Registry{byName: map[string]Skill{}}
}

// Load scans dirs for <dir>/*/SKILL.md in order; later skills replace earlier
// ones by name.
func (r *Registry) Load(dirs ...string) {
	if r.byName == nil {
		r.byName = map[string]Skill{}
	}
	for _, dir := range dirs {
		matches, err := filepath.Glob(filepath.Join(dir, "*", skillFileName))
		if err != nil {
			continue
		}
		sort.Strings(matches)
		for _, path := range matches {
			if skill, ok := readSkill(path); ok {
				r.byName[skill.Name] = skill
			}
		}
	}
}

func readSkill(path string) (Skill, bool) {
	file, err := os.Open(path)
	if err != nil {
		return Skill{}, false
	}
	defer func() { _ = file.Close() }()
	data, err := io.ReadAll(io.LimitReader(file, frontMatterBytes))
	if err != nil && len(data) == 0 {
		return Skill{}, false
	}
	meta := frontMatter(string(data))
	name := strings.TrimSpace(meta["name"])
	if name == "" {
		name = filepath.Base(filepath.Dir(path))
	}
	description := strings.Join(strings.Fields(meta["description"]), " ")
	if runes := []rune(description); len(runes) > descriptionLimit {
		description = string(runes[:descriptionLimit])
	}
	return Skill{
		Name:            name,
		Description:     description,
		Path:            path,
		ModelInvocation: modelInvocation(meta["disable-model-invocation"]),
	}, true
}

func frontMatter(text string) map[string]string {
	lines := strings.Split(text, "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return nil
	}
	out := map[string]string{}
	key := ""
	for _, raw := range lines[1:] {
		line := strings.TrimRight(raw, "\r")
		if strings.TrimSpace(line) == "---" {
			break
		}
		if key != "" && (strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t")) {
			out[key] = strings.TrimSpace(out[key] + " " + strings.TrimSpace(line))
			continue
		}
		name, value, ok := strings.Cut(line, ":")
		name = strings.TrimSpace(name)
		if !ok || name == "" || strings.HasPrefix(name, "#") {
			continue
		}
		value = strings.TrimSpace(value)
		key = name
		switch value {
		case ">", "|", ">-", "|-":
			out[key] = ""
		default:
			out[key] = strings.Trim(value, "\"'")
		}
	}
	return out
}

func modelInvocation(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "true", "yes", "1":
		return false
	default:
		return true
	}
}

// List returns every skill sorted by name.
func (r *Registry) List() []Skill {
	if r == nil || len(r.byName) == 0 {
		return nil
	}
	out := make([]Skill, 0, len(r.byName))
	for _, skill := range r.byName {
		out = append(out, skill)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Invocable returns model-visible skills sorted by name.
func (r *Registry) Invocable() []Skill {
	list := r.List()
	out := make([]Skill, 0, len(list))
	for _, skill := range list {
		if skill.ModelInvocation {
			out = append(out, skill)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// Lookup returns one skill by name.
func (r *Registry) Lookup(name string) (Skill, bool) {
	if r == nil {
		return Skill{}, false
	}
	skill, ok := r.byName[name]
	return skill, ok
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

// Dirs returns the skill search directories: the home's and repository's
// .agents/skills and .ox/skills, then cwd's, deduplicated in order.
func Dirs(home, cwd string) []string {
	var dirs []string
	seen := map[string]bool{}
	add := func(base string) {
		for _, name := range []string{agentsSkillsDir, oxSkillsDir} {
			dir := filepath.Join(base, name)
			if !seen[dir] {
				seen[dir] = true
				dirs = append(dirs, dir)
			}
		}
	}
	if home != "" {
		add(home)
	}
	if cwd != "" {
		seenBase := map[string]bool{}
		for _, base := range []string{ProjectRoot(cwd), cwd} {
			if seenBase[base] {
				continue
			}
			seenBase[base] = true
			add(base)
		}
	}
	return dirs
}
