package transport

import (
	"errors"
	"fmt"
)

var (
	ErrMissingBaseURL             = errors.New("transport: missing base URL")
	ErrMissingAPIKey              = errors.New("transport: missing API key")
	ErrStreamIncomplete           = errors.New("transport: stream ended before terminal event")
	ErrInvalidEffort              = errors.New("transport: invalid effort")
	ErrImageGenerationUnsupported = errors.New("transport: image generation unsupported")
)

// APIError reports a non-2xx HTTP response.
type APIError struct {
	StatusCode int
	Body       string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("transport: HTTP %d: %s", e.StatusCode, e.Body)
}
