package mcp

import (
	"context"
	"net/url"
	"path/filepath"
	"strings"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/bluespada/ox/internal/config"
)

// protocolAttempts returns the versions to try in order. auto starts with the
// legacy initialize handshake, because older servers hang on the stateless
// server/discover request, and falls back to the stateless revision only when
// the server rejects that handshake.
func protocolAttempts(protocol string) []string {
	if protocol == config.ProtocolStateless2026 {
		return []string{config.ProtocolStateless2026}
	}
	return []string{"2025-11-25", config.ProtocolStateless2026}
}

// rejectedProtocol reports whether err means the server does not speak the
// version just offered, so the next attempt should try another one.
func rejectedProtocol(err error) bool {
	if err == nil {
		return false
	}
	text := strings.ToLower(err.Error())
	return strings.Contains(text, "unsupported protocol version") ||
		strings.Contains(text, "method not found") ||
		strings.Contains(text, "-32022")
}

// dialProduction opens the real transport for one entry and negotiates the
// protocol version, retrying a transient failure.
func dialProduction(ctx context.Context, cfg *config.MCPServer, headers map[string]string, onToolsChanged func(), cwd string) (TransportPair, error) {
	client := newClient(onToolsChanged, cwd)
	var stdio *commandTransport
	newTransport := func() (sdkmcp.Transport, error) {
		if cfg.Transport == config.TransportHTTP {
			transport := httpTransport(cfg, headers)
			if handler := newOAuthHandler(cfg, defaultCredentialStore()); handler != nil {
				transport.OAuthHandler = handler
			}
			return transport, nil
		}
		stdio = &commandTransport{cfg: cfg, workdir: cwd}
		return stdio, nil
	}
	var session *sdkmcp.ClientSession
	err := retryConnect(ctx, func(ctx context.Context) error {
		s, err := connectWithProtocol(ctx, cfg.Protocol, newTransport, client)
		if err != nil {
			stderr := ""
			if stdio != nil {
				stderr = stdio.stderr()
			}
			return connectError(cfg.Name, err, stderr)
		}
		session = s
		return nil
	}, nil)
	if err != nil {
		return TransportPair{}, err
	}
	return TransportPair{Session: session}, nil
}

// newClient builds the client that reports a changed tool list through
// onToolsChanged and answers roots/list with the workspace directory.
func newClient(onToolsChanged func(), cwd string) *sdkmcp.Client {
	opts := &sdkmcp.ClientOptions{}
	if onToolsChanged != nil {
		opts.ToolListChangedHandler = func(context.Context, *sdkmcp.ToolListChangedRequest) {
			onToolsChanged()
		}
	}
	if cwd != "" {
		//nolint:staticcheck // roots is deprecated but still needed for older servers
		opts.Capabilities = &sdkmcp.ClientCapabilities{RootsV2: &sdkmcp.RootCapabilities{}}
	}
	client := sdkmcp.NewClient(&sdkmcp.Implementation{Name: "ox", Version: "1.0"}, opts)
	if root := rootFor(cwd); root != nil {
		//nolint:staticcheck // the roots capability still keeps older servers working
		client.AddRoots(root)
	}
	return client
}

// rootFor turns a workspace directory into the one root a server sees.
//
//nolint:staticcheck // roots is deprecated but still advertised to older servers
func rootFor(cwd string) *sdkmcp.Root {
	if strings.TrimSpace(cwd) == "" {
		return nil
	}
	return &sdkmcp.Root{
		URI:  (&url.URL{Scheme: "file", Path: cwd}).String(),
		Name: filepath.Base(cwd),
	}
}

// connectWithProtocol connects the client over one transport, trying each
// protocol version in order and moving to the next only when the server
// rejects the one just offered. The transport is rebuilt per attempt because
// a transport connects once.
func connectWithProtocol(ctx context.Context, protocol string, newTransport func() (sdkmcp.Transport, error), client *sdkmcp.Client) (*sdkmcp.ClientSession, error) {
	attempts := protocolAttempts(protocol)
	var lastErr error
	for i, version := range attempts {
		transport, err := newTransport()
		if err != nil {
			return nil, err
		}
		session, err := client.Connect(ctx, transport, &sdkmcp.ClientSessionOptions{ProtocolVersion: version})
		if err == nil {
			return session, nil
		}
		lastErr = err
		if i == len(attempts)-1 || !rejectedProtocol(err) {
			break
		}
	}
	return nil, lastErr
}
