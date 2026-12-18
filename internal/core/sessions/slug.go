package sessions

import (
	"fmt"
	"path/filepath"
	"strings"
)

// WorkspaceSlug encodes an absolute workspace path into one directory name,
// such as --home-user-proj--. Path separators and colons become dashes.
func WorkspaceSlug(cwd string) (string, error) {
	if cwd == "" {
		return "", fmt.Errorf("sessions: working directory is required")
	}
	abs, err := filepath.Abs(cwd)
	if err != nil {
		return "", fmt.Errorf("sessions: resolve cwd: %w", err)
	}
	cleaned := filepath.ToSlash(filepath.Clean(abs))
	trimmed := strings.TrimPrefix(cleaned, "/")
	replacer := strings.NewReplacer("/", "-", "\\", "-", ":", "-")
	return "--" + replacer.Replace(trimmed) + "--", nil
}
