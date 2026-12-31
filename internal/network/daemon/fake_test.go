package daemon

import (
	"context"
	"net"

	"github.com/bluespada/ox/internal/transport"
)

// fakeServer is a real transport server over a hub with no actions
// registered. It accepts pings (dial+close) and shuts down on ctx end,
// which is all the daemon lifecycle tests assert.
type fakeServer struct{ server *transport.Server }

func (s *fakeServer) Serve(ctx context.Context) error { return s.server.Serve(ctx) }
func (s *fakeServer) Shutdown() error                 { return s.server.Shutdown(context.TODO()) }

func fakeFactory(_ context.Context, listener net.Listener) (Server, error) {
	hub := transport.New()
	server, err := transport.NewServer(listener, hub)
	if err != nil {
		hub.Close()
		return nil, err
	}
	return &fakeServer{server: server}, nil
}
