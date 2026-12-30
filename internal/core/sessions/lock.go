package sessions

import (
	"os"
)

// acquireLock takes an exclusive advisory lock on the session lock file,
// creating it when absent.
func acquireLock(path string) (*fileLock, error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, newError(msgOpenLock, err)
	}
	lock, err := lockFile(file)
	if err != nil {
		_ = file.Close()
		return nil, err
	}
	lock.path = path
	return lock, nil
}

// removeLock releases the lock and removes the lock file, so absence marks a
// closed session. A failed remove leaves only a stale file: the next open
// retakes the flock regardless.
func removeLock(path string, lock *fileLock) {
	if lock == nil {
		return
	}
	lock.release()
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		_ = err
	}
}

// isSessionOpen reports whether another holder owns the session lock. It
// probes with a non-blocking exclusive attempt: a held lock means open, and
// an acquirable one is released at once.
func isSessionOpen(path string) bool {
	file, err := os.OpenFile(path, os.O_RDWR, 0o600)
	if err != nil {
		return false
	}
	lock, err := lockFile(file)
	if err != nil {
		_ = file.Close()
		return true
	}
	lock.release()
	return false
}
