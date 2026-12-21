package sessions

import (
	"os"
)

// acquireLock takes an exclusive advisory lock on the session lock file.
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
	return lock, nil
}
