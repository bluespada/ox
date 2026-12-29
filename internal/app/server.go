package app

import (
	"context"
	"net"
	"sync"

	"github.com/bluespada/ox/internal/transport"
)

// eventServer is the process's event service: one hub, one agent pool over the
// runtime service, and the ttrpc server exposing them. The daemon and the
// embedded run both build it; only the listener, the dialer, and the caller
// that shuts it down differ.
type eventServer struct {
	rt       *runtimeService
	hub      *transport.Hub
	pool     *agentPool
	server   *transport.Server
	stopLogs func()
	closeOne sync.Once
}

// newEventServer builds and registers the event service on listener. It owns
// no working directory: each session carries the cwd its client sent.
// The caller owns the listener and calls Shutdown once.
func newEventServer(ctx context.Context, listener net.Listener, opts *Options) (*eventServer, error) {
	rt := newRuntimeService()
	hub := transport.New()
	pool := newAgentPool(ctx, hub, rt, opts)
	server, err := transport.NewServer(listener, hub)
	if err != nil {
		pool.Close()
		hub.Close()
		rt.shutdown()
		return nil, err
	}
	server.RegisterActions(pool)
	return &eventServer{rt: rt, hub: hub, pool: pool, server: server, stopLogs: streamLogsToHub(hub)}, nil
}

// Serve accepts connections until Shutdown or ctx ends.
func (s *eventServer) Serve(ctx context.Context) error { return s.server.Serve(ctx) }

// Shutdown drains connections, closes every agent, and releases the runtime,
// log observer, and hub. Safe to call more than once.
func (s *eventServer) Shutdown() error {
	var err error
	s.closeOne.Do(func() {
		err = s.server.Shutdown(nil) //nolint:staticcheck // nil waits on the server's bounded shutdown timeout
		s.pool.Close()
		s.rt.shutdown()
		s.stopLogs()
		s.hub.Close()
	})
	return err
}
