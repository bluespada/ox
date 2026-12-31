package mcp

import (
	"fmt"
	"net/url"
	"strconv"

	"github.com/bluespada/ox/internal/config"
)

// ListenForRedirectAt binds the loopback callback on port, or any free port
// when port is zero. A configured callback port must be matched exactly,
// because the authorization server holds the redirect URI the client
// registered.
func ListenForRedirectAt(port int) (*RedirectListener, error) {
	if port <= 0 {
		return ListenForRedirect()
	}
	l, err := listenOnPort(port)
	if err != nil {
		return nil, fmt.Errorf("mcp: oauth: callbackPort %d is taken: %w", port, err)
	}
	return l, nil
}

// RedirectListenerFor binds the callback one server's config asks for: the
// configured callbackUrl's port, the configured callbackPort, or a free port.
func RedirectListenerFor(cfg *config.MCPServer) (*RedirectListener, error) {
	return redirectListenerFor(cfg)
}

// redirectListenerFor binds the callback the server's config asks for: the
// configured callbackUrl's port, the configured callbackPort, or a free port.
func redirectListenerFor(cfg *config.MCPServer) (*RedirectListener, error) {
	port := 0
	if o := cfg.OAuthConfig; o != nil {
		if o.CallbackURL != "" {
			parsed, err := callbackPort(o.CallbackURL)
			if err != nil {
				return nil, err
			}
			port = parsed
		} else if o.CallbackPort > 0 {
			port = o.CallbackPort
		}
	}
	l, err := ListenForRedirectAt(port)
	if err != nil {
		return nil, err
	}
	if o := cfg.OAuthConfig; o != nil && o.CallbackURL != "" {
		// The registered redirect is the configured one, verbatim, so the
		// authorization server matches it exactly.
		l.uri = o.CallbackURL
	}
	return l, nil
}

// callbackPort reads the port out of a loopback callback URL.
func callbackPort(raw string) (int, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return 0, fmt.Errorf("mcp: oauth: callbackUrl %q: %w", raw, err)
	}
	if u.Port() == "" {
		return 80, nil
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil {
		return 0, fmt.Errorf("mcp: oauth: callbackUrl %q: bad port", raw)
	}
	return port, nil
}
