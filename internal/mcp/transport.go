package mcp

import (
	"net/http"
	"strings"

	"github.com/bluespada/ox/internal/protocol"
)

// headerTransport attaches fixed headers to every request of the HTTP transport.
type headerTransport struct {
	base    http.RoundTripper
	headers map[string]string
}

func (t *headerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	for k, v := range t.headers {
		clone.Header.Set(k, v)
	}
	if clone.Header.Get("User-Agent") == "" {
		clone.Header.Set("User-Agent", protocol.UserAgent)
	}
	if clone.Header.Get("Accept") == "" {
		clone.Header.Set("Accept", "application/json, text/event-stream")
	}
	return t.base.RoundTrip(clone)
}

var _ = strings.TrimSpace
