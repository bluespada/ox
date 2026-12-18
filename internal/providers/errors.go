package providers

import (
	"errors"
	"fmt"
)

var (
	ErrMissingBaseURL   = errors.New("providers: missing base URL")
	ErrMissingAPIKey    = errors.New("providers: missing API key")
	ErrStreamIncomplete = errors.New("providers: stream ended before terminal event")
)

// APIError reports a non-2xx HTTP response.
type APIError struct {
	StatusCode int
	Body       string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("providers: HTTP %d: %s", e.StatusCode, e.Body)
}
