package protocol

import "fmt"

// ErrorCode classifies a protocol error carried on the wire.
type ErrorCode string

const (
	CodeInvalidArgument ErrorCode = "invalid_argument"
	CodeNotFound        ErrorCode = "not_found"
	CodeConflict        ErrorCode = "conflict"
	CodeUnavailable     ErrorCode = "unavailable"
	CodeUnsupported     ErrorCode = "unsupported"
	CodeInternal        ErrorCode = "internal"
)

// ErrorPayload is the wire representation of a protocol error. It implements
// error so it can be returned directly from handlers.
type ErrorPayload struct {
	Code    ErrorCode `json:"code"`
	Message string    `json:"message"`
}

// Error implements error.
func (e ErrorPayload) Error() string {
	if e.Message == "" {
		return string(e.Code)
	}
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

