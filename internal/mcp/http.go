package mcp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/bluespada/ox/internal/config"
)

// connectRetryDelays are the waits between attempts to reach a server that
// failed transiently: two retries, 250ms then 1s.
var connectRetryDelays = []time.Duration{250 * time.Millisecond, time.Second}

// httpStatusError carries the status code so retry and auth can tell a
// transient failure from a permanent one.
type httpStatusError struct {
	status int
}

func (e httpStatusError) Error() string { return fmt.Sprintf("http %d", e.status) }

// transient reports whether another attempt could succeed: 408, 429, and the
// 5xx except 501, or a transport error that never reached the server.
func transient(err error) bool {
	if err == nil {
		return false
	}
	var status httpStatusError
	if errors.As(err, &status) {
		s := status.status
		return s == http.StatusRequestTimeout || s == http.StatusTooManyRequests || (s >= 500 && s != http.StatusNotImplemented)
	}
	return strings.Contains(err.Error(), "connection refused") ||
		strings.Contains(err.Error(), "connection reset") ||
		strings.Contains(err.Error(), "no such host") ||
		strings.Contains(err.Error(), "EOF")
}

// needsAuth reports whether err carries a 401 challenge, which a sign-in
// can fix. A plain 403 (a CDN or proxy rejecting the request) is not an
// auth prompt and must surface as a failure with its real error.
func needsAuth(err error) bool {
	if err == nil {
		return false
	}
	var status httpStatusError
	if errors.As(err, &status) {
		return status.status == http.StatusUnauthorized
	}
	text := err.Error()
	return strings.Contains(text, "401") || strings.Contains(text, "needs authentication")
}

// retryConnect calls connect until it succeeds, the error is not transient,
// or the retry budget is spent, waiting delay before each retry.
func retryConnect(ctx context.Context, connect func(context.Context) error, delay func(int) time.Duration) error {
	err := connect(ctx)
	for attempt := 0; err != nil && transient(err) && attempt < len(connectRetryDelays); attempt++ {
		wait := connectRetryDelays[attempt]
		if delay != nil {
			wait = delay(attempt)
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(wait):
		}
		if err = connect(ctx); err == nil {
			return nil
		}
	}
	return err
}

// httpClient builds the client for one remote server. The request timeout
// comes from the config, not a constant, and the fixed headers go on every
// request.
func httpClient(rt http.RoundTripper, headers map[string]string, timeout time.Duration) *http.Client {
	if rt == nil {
		rt = http.DefaultTransport
	}
	if timeout <= 0 {
		timeout = time.Duration(config.DefaultMCPRequestTimeoutMs) * time.Millisecond
	}
	return &http.Client{Timeout: timeout, Transport: &headerTransport{base: rt, headers: headers}}
}

// httpTransport builds the streamable HTTP transport for one remote server.
func httpTransport(cfg *config.MCPServer, headers map[string]string) *sdkmcp.StreamableClientTransport {
	return &sdkmcp.StreamableClientTransport{
		Endpoint: cfg.URL,
		// SDK retry is off: the connect retry above is the only one, so the
		// retry budget is one place.
		MaxRetries: -1,
		HTTPClient: httpClient(nil, headers, time.Duration(cfg.RequestTimeoutMs)*time.Millisecond),
	}
}

// drainAndClose empties a body so the connection can be reused, then closes it.
func drainAndClose(body io.ReadCloser) {
	_, _ = io.Copy(io.Discard, body)
	_ = body.Close()
}
