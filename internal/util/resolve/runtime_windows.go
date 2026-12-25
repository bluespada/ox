//go:build windows

package resolve

import (
	"os"
	"path/filepath"
)

func currentUID() int { return 0 }

// ownedByCurrentUser accepts every file on Windows; the 0700 check still
// applies to the mode bits.
func ownedByCurrentUser(os.FileInfo) bool { return true }

// defaultRuntimeDir is %LOCALAPPDATA%\ox\run.
func defaultRuntimeDir(home string) string {
	if base := os.Getenv("LOCALAPPDATA"); base != "" {
		return filepath.Join(base, "ox", "run")
	}
	return filepath.Join(home, "AppData", "Local", "ox", "run")
}
