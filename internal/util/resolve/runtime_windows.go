//go:build windows

package resolve

import (
	"os"
	"path/filepath"
)

func currentUID() int { return 0 }

// ownedByCurrentUser accepts every file on Windows.
func ownedByCurrentUser(os.FileInfo) bool { return true }

// privateMode accepts every file on Windows: Windows mode bits do not carry
// POSIX permission information, and the runtime dir is per-user.
func privateMode(os.FileInfo) bool { return true }

// defaultRuntimeDir is %LOCALAPPDATA%\ox\run.
func defaultRuntimeDir(home string) string {
	if base := os.Getenv("LOCALAPPDATA"); base != "" {
		return filepath.Join(base, "ox", "run")
	}
	return filepath.Join(home, "AppData", "Local", "ox", "run")
}
