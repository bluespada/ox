package mcp

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Loopback callback branding. TODO(ox-branding): replace the plain-text
// success page with the branded Ox page (logo, CSS) when the design lands.
// The shape (one handler, one result per sign-in) stays the same.
const callbackSuccessText = "Signed in. You can close this window and return to ox.\n"

const loopbackHost = "127.0.0.1"
const loopbackPath = "/callback"

// RedirectListener is the loopback callback server for one sign-in.
type RedirectListener struct {
	server  *http.Server
	ln      net.Listener
	results chan string
	uri     string
}

// ListenForRedirect binds a loopback port (any free port) and starts serving.
func ListenForRedirect() (*RedirectListener, error) {
	return listenOnPort(0)
}

// listenOnPort binds the loopback callback on port, or a free one when port is
// zero, and starts serving.
func listenOnPort(port int) (*RedirectListener, error) {
	ln, err := net.Listen("tcp", net.JoinHostPort(loopbackHost, strconv.Itoa(port)))
	if err != nil {
		return nil, fmt.Errorf("mcp: oauth: listen: %w", err)
	}
	results := make(chan string, 1)
	mux := http.NewServeMux()
	mux.HandleFunc(loopbackPath, func(w http.ResponseWriter, req *http.Request) {
		select {
		case results <- req.URL.String():
		default:
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte(callbackSuccessText))
	})
	server := &http.Server{Handler: mux}
	l := &RedirectListener{server: server, ln: ln, results: results, uri: "http://" + ln.Addr().String() + loopbackPath}
	logScope.Debugf("oauth callback listening addr=%s", ln.Addr().String())
	go func() { _ = server.Serve(ln) }()
	return l, nil
}

// URL reports the exact redirect URI bound.
func (l *RedirectListener) URL() string {
	if l == nil {
		return ""
	}
	return l.uri
}

// Await waits for the browser callback, then stops the listener.
func (l *RedirectListener) Await(ctx context.Context) (string, error) {
	defer func() { _ = l.Close() }()
	select {
	case got := <-l.results:
		if got == "" {
			return "", fmt.Errorf("mcp: oauth: callback listener stopped before the browser returned")
		}
		return got, nil
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

// Close stops the server and frees the port. Safe to call more than once.
func (l *RedirectListener) Close() error {
	if l == nil {
		return nil
	}
	var err error
	if l.ln != nil {
		err = l.ln.Close()
	}
	if l.server != nil {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if serr := l.server.Shutdown(ctx); err == nil {
			err = serr
		}
	}
	if err != nil && isClosedErr(err) {
		return nil
	}
	return err
}

func isClosedErr(err error) bool {
	return strings.Contains(err.Error(), "use of closed network connection")
}

// CodeFromRedirect extracts code and state from a callback URL. An error
// param from the authorization server is reported with its own reason.
func CodeFromRedirect(raw string) (code, state string, err error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", "", fmt.Errorf("mcp: oauth: the redirect URL is not a URL: %w", err)
	}
	q := u.Query()
	if e := q.Get("error"); e != "" {
		desc := q.Get("error_description")
		if desc != "" {
			return "", "", fmt.Errorf("mcp: oauth: authorization failed: %s: %s", e, desc)
		}
		return "", "", fmt.Errorf("mcp: oauth: authorization failed: %s", e)
	}
	code = q.Get("code")
	if code == "" {
		return "", "", fmt.Errorf("mcp: oauth: callback carried no code")
	}
	return code, q.Get("state"), nil
}
