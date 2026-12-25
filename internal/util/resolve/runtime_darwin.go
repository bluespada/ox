//go:build darwin

package resolve

import (
	"os"
	"path/filepath"
	"syscall"
)

func currentUID() int { return os.Getuid() }

// ownedByCurrentUser reports whether info names a file owned by this uid.
func ownedByCurrentUser(info os.FileInfo) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(stat.Uid) == os.Getuid()
}

// defaultRuntimeDir is $XDG_RUNTIME_DIR/ox when set, else
// ~/Library/Application Support/ox/run: macOS has no XDG runtime dir.
func defaultRuntimeDir(home string) string {
	if base := os.Getenv("XDG_RUNTIME_DIR"); base != "" {
		return filepath.Join(base, "ox")
	}
	return filepath.Join(home, "Library", "Application Support", "ox", "run")
}
