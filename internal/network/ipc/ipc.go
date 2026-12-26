// Package ipc is the Unix-domain-socket implementation of network.Transport.
package ipc

import (
	"context"
	"fmt"
	"net"
	"os"

	"github.com/bluespada/ox/internal/util/resolve"
)

// Transport listens and dials the daemon socket owned by a resolver, so callers
// do not pass a path around.
type Transport struct {
	resolver resolve.Resolver
}

// New returns the IPC transport over resolver's daemon socket.
func New(r resolve.Resolver) *Transport { return &Transport{resolver: r} }

// Listen creates the runtime dir and listens on the resolver's socket. A stale
// socket left by a dead process is removed; a live listener is reported as an
// error instead of being replaced.
func (t *Transport) Listen(string) (net.Listener, error) {
	path := t.resolver.Socket()
	if _, err := t.resolver.EnsureRuntimeDir(); err != nil {
		return nil, err
	}
	if _, err := os.Lstat(path); err == nil {
		conn, dialErr := net.Dial("unix", path)
		if dialErr == nil {
			_ = conn.Close()
			return nil, fmt.Errorf("ipc: socket %s is already listening", path)
		}
		if err := os.Remove(path); err != nil {
			return nil, fmt.Errorf("ipc: remove stale socket: %w", err)
		}
	} else if !os.IsNotExist(err) {
		return nil, fmt.Errorf("ipc: stat socket: %w", err)
	}
	return net.Listen("unix", path)
}

// Dial connects to the resolver's socket.
func (t *Transport) Dial(ctx context.Context, _ string) (net.Conn, error) {
	var dialer net.Dialer
	return dialer.DialContext(ctx, "unix", t.resolver.Socket())
}
