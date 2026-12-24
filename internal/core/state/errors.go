// Package state runs state changes as actor messages: one goroutine owns the
// state value and applies each message in order. Producers write messages into
// a bounded lock-free ring, so sending allocates nothing and takes no lock.
package state

import "errors"

var (
	// ErrInvalidCapacity reports a negative ring capacity.
	ErrInvalidCapacity = errors.New("state: invalid capacity")
	// ErrNilApply reports a nil apply function passed to New.
	ErrNilApply = errors.New("state: nil apply")
	// ErrClosed reports a send on a stopped actor.
	ErrClosed = errors.New("state: closed")
	// ErrFull reports a send when the ring has no free slot.
	ErrFull = errors.New("state: queue full")
	// ErrNilRequest reports a nil ReadReq passed to Read.
	ErrNilRequest = errors.New("state: nil read request")
)
