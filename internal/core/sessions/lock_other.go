//go:build !unix && !windows

package sessions

import "os"

// fileLock is a no-op on platforms without flock.
type fileLock struct {
	f    *os.File
	path string
}

func lockFile(f *os.File) (*fileLock, error) {
	return &fileLock{f: f}, nil
}

func (l *fileLock) release() {
	if l == nil || l.f == nil {
		return
	}
	_ = l.f.Close()
	l.f = nil
}
