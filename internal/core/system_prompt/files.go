package system_prompt

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/bluespada/ox/internal/core/skills"
)

var projectInstructionFiles = []string{"AGENTS.md", "CLAUDE.md", "GEMINI.md"}

// LoadGlobalInstructions reads <home>/.ox/AGENTS.md when present.
func LoadGlobalInstructions(home string) ([]File, error) {
	if home == "" {
		return nil, nil
	}
	file, ok, err := readContextFile(filepath.Join(home, ".ox", "AGENTS.md"))
	if err != nil || !ok {
		return nil, err
	}
	return []File{file}, nil
}

// LoadProjectInstructions reads AGENTS.md, CLAUDE.md and GEMINI.md from the
// repository root down to cwd, outermost first, skipping missing files.
func LoadProjectInstructions(cwd string) ([]File, error) {
	if cwd == "" {
		return nil, nil
	}
	abs, err := filepath.Abs(cwd)
	if err != nil {
		return nil, fmt.Errorf("system_prompt: working directory: %w", err)
	}
	root := skills.ProjectRoot(abs)
	var dirs []string
	for dir := abs; ; dir = filepath.Dir(dir) {
		dirs = append(dirs, dir)
		if dir == root {
			break
		}
		if parent := filepath.Dir(dir); parent == dir {
			break
		}
	}
	for i, j := 0, len(dirs)-1; i < j; i, j = i+1, j-1 {
		dirs[i], dirs[j] = dirs[j], dirs[i]
	}
	var files []File
	for _, dir := range dirs {
		for _, name := range projectInstructionFiles {
			file, ok, err := readContextFile(filepath.Join(dir, name))
			if err != nil {
				return nil, err
			}
			if ok {
				files = append(files, file)
			}
		}
	}
	return files, nil
}

func readContextFile(path string) (File, bool, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return File{}, false, nil
	}
	if err != nil {
		return File{}, false, fmt.Errorf("system_prompt: read %s: %w", path, err)
	}
	body := strings.TrimSpace(string(data))
	if runes := []rune(body); len(runes) > MaxContextFileChars {
		body = string(runes[:MaxContextFileChars]) + "\n…[truncated; full file: " + path + "]"
	}
	return File{Path: path, Body: body}, true, nil
}
