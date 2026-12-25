package providers

import "errors"

var (
	// ErrUnknownWireAPI reports a wire API with no registered client.
	ErrUnknownWireAPI = errors.New("providers: unknown wire api")
	// ErrInvalidWireAPI reports an empty wire API passed to Register.
	ErrInvalidWireAPI = errors.New("providers: invalid wire api")
	// ErrNilFactory reports a nil factory passed to Register.
	ErrNilFactory = errors.New("providers: nil factory")
	// ErrNilRegistry reports a Register call on a nil registry.
	ErrNilRegistry = errors.New("providers: nil registry")
	// ErrInvalidEffort reports an effort level the provider mapping does not accept.
	ErrInvalidEffort = errors.New("providers: invalid effort")
)
