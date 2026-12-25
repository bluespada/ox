package state

import (
	"context"
	"runtime"
	"sync/atomic"
)

// ReadReq is one read's caller-owned slot. fn runs on the owner goroutine with
// the live state and done is set once it returns. Build one per reading
// goroutine and reuse it: a ReadReq serves one read at a time and must not be
// copied after NewReadReq.
type ReadReq[S any] struct {
	fn   func(*S)
	done atomic.Bool
}

// NewReadReq returns a read request that runs fn with the live state. The
// request allocates once here, so every later Actor.Read that reuses it
// allocates nothing.
func NewReadReq[S any](fn func(*S)) *ReadReq[S] {
	if fn == nil {
		return nil
	}
	return &ReadReq[S]{fn: fn}
}

// readRing is a bounded lock-free queue of read requests, sized like the
// message ring so a read never waits for a producer lock.
type readRing[S any] struct {
	cells []readCell[S]
	mask  uint64
	size  uint64
	head  atomic.Uint64
	tail  uint64
}

type readCell[S any] struct {
	seq atomic.Uint64
	req *ReadReq[S]
	_   [cacheLine - 8]byte
}

func newReadRing[S any](capacity int) *readRing[S] {
	size := uint64(2)
	for size < uint64(capacity) {
		size <<= 1
	}
	r := &readRing[S]{cells: make([]readCell[S], size), mask: size - 1, size: size}
	for i := range r.cells {
		r.cells[i].seq.Store(uint64(i))
	}
	return r
}

func (r *readRing[S]) write(req *ReadReq[S]) bool {
	for {
		pos := r.head.Load()
		c := &r.cells[pos&r.mask]
		seq := c.seq.Load()
		switch {
		case seq == pos:
			if r.head.CompareAndSwap(pos, pos+1) {
				c.req = req
				c.seq.Store(pos + 1)
				return true
			}
		case seq < pos:
			return false
		}
	}
}

func (r *readRing[S]) read() (*ReadReq[S], bool) {
	pos := r.tail
	c := &r.cells[pos&r.mask]
	if c.seq.Load() != pos+1 {
		return nil, false
	}
	req := c.req
	c.req = nil
	c.seq.Store(pos + r.size)
	r.tail = pos + 1
	return req, true
}

// Actor owns one state value and applies messages to it in order on a single
// goroutine. Send takes an atomic slot claim and Read hands the owner a
// request, so neither acquires a mutex; the state is reachable only from the
// owner goroutine.
//
// Ownership contract:
//   - Run is the only writer of state. It applies queued messages in the
//     order Send accepted them and answers queued reads.
//   - Messages are the only mutation path. Send copies the caller's message
//     value into the ring and never touches it after the call, so the caller
//     may reuse or mutate its own copy immediately.
//   - Read is the only way to observe state from another goroutine. Its
//     function runs on the owner goroutine and must treat the state as
//     read-only; the caller holds no lock while Read is in flight, so a Read
//     cannot deadlock with the owner's apply.
//   - Send and Read never block. A full message ring returns ErrFull without
//     accepting the message; a Close leaves accepted messages to be drained
//     before Run returns and makes later Send and Read calls return ErrClosed.
//   - Each reading goroutine owns its ReadReq; two goroutines must never share
//     one because the done flag belongs to a single in-flight read.
type Actor[S, M any] struct {
	apply    func(*S, M)
	msgs     *ring[M]
	reads    *readRing[S]
	wakeup   chan struct{}
	closed   atomic.Bool
	stopping atomic.Bool
	stopped  atomic.Bool
	state    S
}

const defaultCapacity = 64

// New returns an actor holding initial whose owner applies each message with
// apply. capacity rounds the rings up to a power of two of at least 2 and
// bounds both the undelivered messages and the concurrent reads.
func New[S, M any](initial S, capacity int, apply func(*S, M)) (*Actor[S, M], error) {
	if capacity < 0 {
		return nil, ErrInvalidCapacity
	}
	if apply == nil {
		return nil, ErrNilApply
	}
	if capacity == 0 {
		capacity = defaultCapacity
	}
	return &Actor[S, M]{
		apply:  apply,
		msgs:   newRing[M](capacity),
		reads:  newReadRing[S](capacity),
		wakeup: make(chan struct{}, 1),
		state:  initial,
	}, nil
}

// Send queues m for the owner. It never blocks: a full ring returns ErrFull
// and a stopped actor returns ErrClosed.
func (a *Actor[S, M]) Send(m M) error {
	if a == nil || a.closed.Load() {
		return ErrClosed
	}
	if !a.msgs.write(m) {
		return ErrFull
	}
	a.wake()
	return nil
}

// wake nudges the owner out of its idle wait. The channel is buffered one deep:
// a signal already pending means the owner has work it has not drained yet.
func (a *Actor[S, M]) wake() {
	select {
	case a.wakeup <- struct{}{}:
	default:
	}
}

// Read runs req's function with the live state on the owner goroutine and
// waits for it to return. It returns ErrClosed once the actor stopped and
// ErrFull when the read ring has no free slot.
func (a *Actor[S, M]) Read(req *ReadReq[S]) error {
	if a == nil {
		return ErrClosed
	}
	if req == nil {
		return ErrNilRequest
	}
	if a.closed.Load() {
		return ErrClosed
	}
	req.done.Store(false)
	if !a.reads.write(req) {
		return ErrFull
	}
	a.wake()
	for !req.done.Load() {
		if a.stopped.Load() {
			if req.done.Load() {
				return nil
			}
			return ErrClosed
		}
		runtime.Gosched()
	}
	return nil
}

// Close stops accepting messages and lets Run drain what was accepted.
func (a *Actor[S, M]) Close() {
	if a == nil {
		return
	}
	a.closed.Store(true)
	a.stopping.Store(true)
	a.wake()
}

// Run applies queued messages until ctx is done or Close is called, then
// drains the remaining messages, signals pending reads closed, and returns.
// Run is the actor's only writer.
func (a *Actor[S, M]) Run(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	for {
		if a.stopping.Load() || ctx.Err() != nil {
			for a.step() {
			}
			a.closed.Store(true)
			a.stopped.Store(true)
			return nil
		}
		if a.step() {
			continue
		}
		select {
		case <-a.wakeup:
		case <-ctx.Done():
		}
	}
}

// step applies every queued message and answers queued reads, reporting
// whether any work ran.
func (a *Actor[S, M]) step() bool {
	worked := a.applyMessages()
	for {
		req, ok := a.reads.read()
		if !ok {
			return worked
		}
		// A Send that returned before this read was queued publishes its
		// message first, but the messages loop above may have run in between
		// and seen the ring empty. Drain again so the read observes it.
		a.applyMessages()
		req.fn(&a.state)
		req.done.Store(true)
		worked = true
	}
}

// applyMessages applies every queued message and reports whether any ran.
func (a *Actor[S, M]) applyMessages() bool {
	worked := false
	for {
		m, ok := a.msgs.read()
		if !ok {
			return worked
		}
		a.apply(&a.state, m)
		worked = true
	}
}
