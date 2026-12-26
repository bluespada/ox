// Package ipc is the Unix-domain-socket implementation of network.Transport.
package ipc

import (
	"context"
	"net"
)

// Transport listens and dials Unix sockets.
type Transport struct{}

// New returns the IPC transport.
func New() *Transport { return &Transport{} }

// Listen creates a Unix socket listener at address.
func (Transport) Listen(address string) (net.Listener, error) {
	return net.Listen("unix", address)
}

// Dial connects to a Unix socket listener at address.
func (Transport) Dial(ctx context.Context, address string) (net.Conn, error) {
	var dialer net.Dialer
	return dialer.DialContext(ctx, "unix", address)
}
