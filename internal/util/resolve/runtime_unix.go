//go:build !windows && !darwin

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

// privateMode reports whether info grants group or other access.
func privateMode(info os.FileInfo) bool { return info.Mode().Perm()&0o077 == 0 }

// defaultRuntimeDir is $XDG_RUNTIME_DIR/ox when the variable is set and the
// directory exists, else $TMPDIR/ox, else os.TempDir()/ox.
func defaultRuntimeDir(string) string {
	if base := os.Getenv("XDG_RUNTIME_DIR"); base != "" {
		if info, err := os.Stat(base); err == nil && info.IsDir() {
			return filepath.Join(base, "ox")
		}
	}
	if base := os.Getenv("TMPDIR"); base != "" {
		return filepath.Join(base, "ox")
	}
	return filepath.Join(os.TempDir(), "ox")
}
