package state

import "sync/atomic"

const cacheLine = 64

// cell is one ring slot. seq holds the position the slot currently holds:
// empty when seq == position, filled when seq == position+1, and replaced by
// position+size once the consumer frees it for the next lap.
type cell[M any] struct {
	seq atomic.Uint64
	msg M
	_   [cacheLine]byte
}

// ring is a bounded lock-free FIFO: producers claim a slot with a CAS on head,
// and the single consumer advances tail without a CAS. The size is a power of
// two of at least 2, so a slot freed for the next lap is always distinguishable
// from the one still holding the previous lap's value.
type ring[M any] struct {
	cells []cell[M]
	mask  uint64
	size  uint64
	head  atomic.Uint64
	tail  uint64
}

func newRing[M any](capacity int) *ring[M] {
	size := uint64(2)
	for size < uint64(capacity) {
		size <<= 1
	}
	r := &ring[M]{cells: make([]cell[M], size), mask: size - 1, size: size}
	for i := range r.cells {
		r.cells[i].seq.Store(uint64(i))
	}
	return r
}

// write appends m when a slot is free and reports whether it did.
func (r *ring[M]) write(m M) bool {
	for {
		pos := r.head.Load()
		c := &r.cells[pos&r.mask]
		seq := c.seq.Load()
		switch {
		case seq == pos:
			if r.head.CompareAndSwap(pos, pos+1) {
				c.msg = m
				c.seq.Store(pos + 1)
				return true
			}
		case seq < pos:
			return false
		}
	}
}

// read removes the oldest message when one is ready and clears the slot so
// the message's pointers are not retained.
func (r *ring[M]) read() (M, bool) {
	pos := r.tail
	c := &r.cells[pos&r.mask]
	if c.seq.Load() != pos+1 {
		var zero M
		return zero, false
	}
	msg := c.msg
	var zero M
	c.msg = zero
	c.seq.Store(pos + r.size)
	r.tail = pos + 1
	return msg, true
}
