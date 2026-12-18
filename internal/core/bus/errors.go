package bus

import "errors"

var (
	// ErrInvalidCapacity reports a negative per-handler queue capacity.
	ErrInvalidCapacity = errors.New("bus: invalid capacity")
	// ErrClosed reports an operation on a shut down bus.
	ErrClosed = errors.New("bus: closed")
	// ErrInvalidKey reports an empty event key.
	ErrInvalidKey = errors.New("bus: invalid key")
	// ErrNilHandler reports a nil handler passed to On.
	ErrNilHandler = errors.New("bus: nil handler")
	// ErrTypeMismatch reports a payload or handler type that differs from the
	// type already registered for the key.
	ErrTypeMismatch = errors.New("bus: type mismatch")
)
