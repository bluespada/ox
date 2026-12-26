package network

import (
	"context"
	"net"
	"time"

	"github.com/containerd/ttrpc"

	"github.com/bluespada/ox/internal/logger"
)

var serverLog = logger.NewScope("network/server")

// DefaultShutdownTimeout bounds Server.Shutdown when the caller passes a nil
// context.
const DefaultShutdownTimeout = 5 * time.Second

// Server wraps a ttrpc server over a listener so callers share one lifecycle:
// Serve blocks, Shutdown drains connections with a bounded wait, and Close
// drops them immediately.
type Server struct {
	srv      *ttrpc.Server
	listener net.Listener
}

// NewServer builds a ttrpc server for l.
func NewServer(l net.Listener) (*Server, error) {
	srv, err := ttrpc.NewServer()
	if err != nil {
		return nil, err
	}
	return &Server{srv: srv, listener: l}, nil
}

// TTRPC returns the underlying server for service registration.
func (s *Server) TTRPC() *ttrpc.Server { return s.srv }

// Addr reports the listener address.
func (s *Server) Addr() net.Addr { return s.listener.Addr() }

// Serve accepts connections until the server closes.
func (s *Server) Serve(ctx context.Context) error {
	serverLog.Infof("serve addr=%s", s.Addr())
	err := s.srv.Serve(ctx, s.listener)
	serverLog.Infof("serve stopped: %v", err)
	return err
}

// Shutdown stops accepting connections and waits for the active ones to drain.
// A nil context waits up to DefaultShutdownTimeout; when the wait expires the
// server is closed to force active connections down.
func (s *Server) Shutdown(ctx context.Context) error {
	if ctx == nil {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.Background(), DefaultShutdownTimeout)
		defer cancel()
	}
	err := s.srv.Shutdown(ctx)
	if err != nil {
		_ = s.srv.Close()
	}
	return err
}

// Close closes the server and its listener without waiting.
func (s *Server) Close() error {
	serverLog.Infof("close")
	err := s.srv.Close()
	if err != nil {
		serverLog.Warnf("close: %v", err)
	}
	return err
}
