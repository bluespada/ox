package resolve

import (
	"fmt"
	"os"
	"path/filepath"
)

const (
	socketFileName = "ox.sock"
	pidFileName    = "ox.pid"
	lockFileName   = "ox.lock"
	logFileName    = "ox.log"
)

// RuntimeDir is where the daemon keeps its socket, pid, lock, and log files.
// The platform rule lives in the build-tagged defaultRuntimeDir.
func (r Resolver) RuntimeDir() string { return defaultRuntimeDir(r.home) }

// EnsureRuntimeDir creates the runtime dir with mode 0700 and refuses a dir
// owned by another UID or with group/other bits set.
func (r Resolver) EnsureRuntimeDir() (string, error) {
	dir := r.RuntimeDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("resolve: runtime dir: %w", err)
	}
	info, err := os.Stat(dir)
	if err != nil {
		return "", fmt.Errorf("resolve: runtime dir: %w", err)
	}
	if info.Mode().Perm()&0o077 != 0 {
		return "", fmt.Errorf("resolve: runtime dir %s has mode %#o, want 0700", dir, info.Mode().Perm())
	}
	if !ownedByCurrentUser(info) {
		return "", fmt.Errorf("resolve: runtime dir %s is not owned by uid %d", dir, currentUID())
	}
	return dir, nil
}

// Socket is the unix socket path the daemon listens on.
func (r Resolver) Socket() string { return filepath.Join(r.RuntimeDir(), socketFileName) }

// PIDFile is where the daemon writes its pid.
func (r Resolver) PIDFile() string { return filepath.Join(r.RuntimeDir(), pidFileName) }

// LockFile is the flock the daemon holds while running.
func (r Resolver) LockFile() string { return filepath.Join(r.RuntimeDir(), lockFileName) }

// LogFile is where a detached daemon writes its output.
func (r Resolver) LogFile() string { return filepath.Join(r.RuntimeDir(), logFileName) }
