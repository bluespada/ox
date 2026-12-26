package sessions

import (
	"runtime"
	"sync/atomic"
)

// spinLock is an exclusive lock built from one atomic CAS flag instead of a
// sync.Mutex. The session is held by one agent goroutine, so contention is
// rare and the fast path is a single CompareAndSwap.
type spinLock struct {
	held atomic.Bool
}

// Lock acquires the lock, yielding while another goroutine holds it.
func (l *spinLock) Lock() {
	for !l.held.CompareAndSwap(false, true) {
		runtime.Gosched()
	}
}

// Unlock releases the lock.
func (l *spinLock) Unlock() {
	l.held.Store(false)
}

// RLock acquires the lock for reading; one owner serializes reader and writer.
func (l *spinLock) RLock() { l.Lock() }

// RUnlock releases a read lock.
func (l *spinLock) RUnlock() { l.Unlock() }
