//go:build windows

package sessions

import (
	"os"
	"syscall"
	"unsafe"
)

var (
	kernel32         = syscall.NewLazyDLL("kernel32.dll")
	procLockFileEx   = kernel32.NewProc("LockFileEx")
	procUnlockFileEx = kernel32.NewProc("UnlockFileEx")
)

const (
	lockfileFailImmediately = 0x00000001
	lockfileExclusiveLock   = 0x00000002
	errorLockViolation      = syscall.Errno(33)
)

// fileLock is an exclusive byte-range lock held on the session lock file.
type fileLock struct {
	f    *os.File
	path string
}

func lockFile(f *os.File) (*fileLock, error) {
	var overlapped syscall.Overlapped
	result, _, callErr := procLockFileEx.Call(
		f.Fd(),
		uintptr(lockfileExclusiveLock|lockfileFailImmediately),
		0,
		1,
		0,
		uintptr(unsafe.Pointer(&overlapped)),
	)
	if result == 0 {
		if callErr == errorLockViolation {
			return nil, ErrLocked
		}
		if callErr != nil && callErr != syscall.Errno(0) {
			return nil, callErr
		}
		return nil, ErrLocked
	}
	return &fileLock{f: f}, nil
}

func (l *fileLock) release() {
	if l == nil || l.f == nil {
		return
	}
	var overlapped syscall.Overlapped
	_, _, _ = procUnlockFileEx.Call(l.f.Fd(), 0, 1, 0, uintptr(unsafe.Pointer(&overlapped)))
	_ = l.f.Close()
	l.f = nil
}
