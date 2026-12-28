package transport

import (
	"context"
	"net"

	"github.com/containerd/ttrpc"

	"github.com/bluespada/ox/internal/logger"
	"github.com/bluespada/ox/internal/network"
	pb "github.com/bluespada/ox/internal/protobuf/v1"
	"github.com/bluespada/ox/internal/protocol"
)

var rpcLog = logger.NewScope("transport/rpc")

// Service implements the ttrpc Events service over a Hub.
type Service struct {
	Hub *Hub
}

// Publish implements pb.EventsService.
func (s *Service) Publish(_ context.Context, ev *pb.Event) (*pb.PublishResponse, error) {
	envelope := protocol.EnvelopeFromProto(ev)
	return &pb.PublishResponse{Seq: s.Hub.Publish(&envelope)}, nil
}

// Subscribe implements pb.EventsService: it streams matching events until the
// client cancels or the stream fails.
func (s *Service) Subscribe(ctx context.Context, req *pb.SubscribeRequest, stream pb.Events_SubscribeServer) error {
	ch, cancel := s.Hub.Subscribe(protocol.SubscribeFromProto(req))
	defer cancel()
	for {
		select {
		case ev, ok := <-ch:
			if !ok {
				return nil
			}
			if err := stream.Send(ev.Proto()); err != nil {
				return err
			}
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// Serve registers the hub on a ttrpc server and serves l until it closes.
func Serve(ctx context.Context, l net.Listener, hub *Hub) error {
	srv, err := NewServer(l, hub)
	if err != nil {
		return err
	}
	defer srv.Close()
	return srv.Serve(ctx)
}

// Server owns the ttrpc server that serves one Events hub over a listener.
type Server struct {
	srv *network.Server
	hub *Hub
}

// NewServer builds a ttrpc server on l for hub.
func NewServer(l net.Listener, hub *Hub) (*Server, error) {
	srv, err := network.NewServer(l)
	if err != nil {
		return nil, err
	}
	pb.RegisterEventsService(srv.TTRPC(), &Service{Hub: hub})
	return &Server{srv: srv, hub: hub}, nil
}

// Serve accepts connections until the server closes.
func (s *Server) Serve(ctx context.Context) error {
	rpcLog.Infof("serve addr=%s", s.Addr())
	err := s.srv.Serve(ctx)
	rpcLog.Infof("serve stopped: %v", err)
	return err
}

// Addr reports the listener address.
func (s *Server) Addr() net.Addr { return s.srv.Addr() }

// Shutdown drains connections with a bounded wait; a nil context waits up to
// network.DefaultShutdownTimeout.
func (s *Server) Shutdown(ctx context.Context) error {
	rpcLog.Infof("shutdown")
	return s.srv.Shutdown(ctx)
}

// Close closes the server without waiting.
func (s *Server) Close() error {
	return s.srv.Close()
}

// Client is one ttrpc connection to an Events service.
type Client struct {
	conn    net.Conn
	client  *ttrpc.Client
	events  pb.EventsClient
	actions pb.ActionsService
}

// NewClient wraps an established connection.
func NewClient(conn net.Conn) *Client {
	tc := ttrpc.NewClient(conn)
	return &Client{conn: conn, client: tc, events: pb.NewEventsClient(tc), actions: pb.NewActionsClient(tc)}
}

// Publish sends one event and returns its assigned sequence.
func (c *Client) Publish(ctx context.Context, ev *protocol.Envelope) (uint64, error) {
	resp, err := c.events.Publish(ctx, ev.Proto())
	if err != nil {
		rpcLog.Warnf("publish channel=%s topic=%s: %v", ev.Channel, ev.Topic, err)
		return 0, err
	}
	return resp.Seq, nil
}

// Subscription is one live event stream.
type Subscription struct {
	C      <-chan protocol.Envelope
	Cancel func()
}

// Subscribe opens the stream for req and pumps events into the returned
// channel until the stream ends or Cancel runs.
func (c *Client) Subscribe(ctx context.Context, req protocol.SubscribeRequest) (*Subscription, error) {
	rpcLog.Infof("subscribe channel=%s session=%s from=%d", req.Channel, req.SessionID, req.FromSeq)
	ctx, cancel := context.WithCancel(ctx)
	stream, err := c.events.Subscribe(ctx, req.Proto())
	if err != nil {
		rpcLog.Warnf("subscribe channel=%s: %v", req.Channel, err)
		cancel()
		return nil, err
	}
	out := make(chan protocol.Envelope, SubscriberBuffer)
	go func() {
		defer close(out)
		for {
			ev, err := stream.Recv()
			if err != nil {
				return
			}
			select {
			case out <- protocol.EnvelopeFromProto(ev):
			case <-ctx.Done():
				return
			}
		}
	}()
	return &Subscription{C: out, Cancel: cancel}, nil
}

// Close closes the connection.
func (c *Client) Close() error {
	return c.client.Close()
}
