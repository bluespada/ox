package statusline

import (
	"os"
	"path/filepath"
	"strings"
)

// shortCWD renders cwd for the footer: a path at or under the user's home is
// shown relative to it with a leading ~, anything else stays absolute. When
// the home directory cannot be resolved the path is returned unchanged.
func shortCWD(cwd string) string {
	if cwd == "" {
		return ""
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return cwd
	}
	return foldHome(cwd, home)
}

// foldHome folds cwd under home into a ~-relative path. Both are compared
// after clean, so separators differ by platform through filepath.
func foldHome(cwd, home string) string {
	if cwd == "" || home == "" {
		return cwd
	}
	rel, err := filepath.Rel(home, cwd)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return cwd
	}
	if rel == "." {
		return "~"
	}
	return "~" + string(filepath.Separator) + rel
}
