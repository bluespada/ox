package mcp

import (
	"net/http"
	"strings"
	"time"
)

const httpTimeout = 60 * time.Second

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
	if clone.Header.Get("Accept") == "" {
		clone.Header.Set("Accept", "application/json, text/event-stream")
	}
	return t.base.RoundTrip(clone)
}

func headerClient(base http.RoundTripper, headers map[string]string) *http.Client {
	if base == nil {
		base = http.DefaultTransport
	}
	return &http.Client{Timeout: httpTimeout, Transport: &headerTransport{base: base, headers: headers}}
}

var _ = strings.TrimSpace
