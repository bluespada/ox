package app

import (
	"context"
	"net"
	"os"
	"sync"
	"time"

	"github.com/bluespada/ox/internal/auth"
	"github.com/bluespada/ox/internal/core/agent"
	"github.com/bluespada/ox/internal/logger"
	oxmcp "github.com/bluespada/ox/internal/mcp"
	"github.com/bluespada/ox/internal/protocol"
	oxruntime "github.com/bluespada/ox/internal/runtime"
	"github.com/bluespada/ox/internal/transport"
)

// hubAdapter adapts *transport.Hub to agent.Hub.
type hubAdapter struct{ hub *transport.Hub }

func (a hubAdapter) Publish(env *protocol.Envelope) uint64 { return a.hub.Publish(env) }
func (a hubAdapter) Seq(channel protocol.Channel) uint64   { return a.hub.Seq(channel) }
func (a hubAdapter) Subscribe(req protocol.SubscribeRequest) (events <-chan protocol.Envelope, cancel func()) {
	return a.hub.Subscribe(req)
}
func (a hubAdapter) Subscribers(channel protocol.Channel, sessionID string) int {
	return a.hub.Subscribers(channel, sessionID)
}

// eventServer is the process's event service: one hub, one agent registry,
// and the ttrpc server exposing them. The daemon and the embedded run both
// build it; only the listener, the dialer, and the caller that shuts it
// down differ.
type eventServer struct {
	registry *agent.Registry
	manager  *oxruntime.Manager
	hub      *transport.Hub
	server   *transport.Server
	mcp      *oxmcp.Shared
	stopLogs func()
	closeOne sync.Once
}

// newEventServer builds and registers the event service on listener. It owns
// no working directory: each session carries the cwd its client sent. The
// caller owns the listener and calls Shutdown once.
func newEventServer(ctx context.Context, listener net.Listener, opts *Options) (*eventServer, error) {
	mgr := oxruntime.NewManager(0)
	hub := transport.New()
	noSession := false
	if opts != nil {
		noSession = opts.NoSession
	}
	mcp := oxmcp.NewShared(ctx, mcpCWD(opts), auth.DefaultResolver())
	registry := agent.NewRegistry(agent.RegistryDeps{
		Ctx:       ctx,
		Hub:       hubAdapter{hub},
		NoSession: noSession,
		Manager:   mgr,
		MCP:       mcp,
	})
	mcp.SetStateListener(func(states []oxmcp.ServerState) {
		registry.PublishMCPState(oxmcp.Summaries(states))
	})
	server, err := transport.NewServer(listener, hub)
	if err != nil {
		registry.Close()
		mcp.Close()
		hub.Close()
		_ = mgr.Close(context.TODO())
		return nil, err
	}
	server.RegisterActions(registry)
	return &eventServer{registry: registry, manager: mgr, hub: hub, server: server, mcp: mcp, stopLogs: streamLogsToHub(hub)}, nil
}

// mcpCWD is the directory the daemon-wide MCP layers resolve from: the cwd the
// app resolved, or the daemon process's own directory when it was spawned
// without one.
func mcpCWD(opts *Options) string {
	if opts != nil && opts.CWD != "" {
		return opts.CWD
	}
	dir, err := os.Getwd()
	if err != nil {
		return ""
	}
	return dir
}

// Serve accepts connections until Shutdown or ctx ends.
func (s *eventServer) Serve(ctx context.Context) error { return s.server.Serve(ctx) }

// Shutdown drains connections, closes every agent, and releases the runtime,
// log observer, and hub. Safe to call more than once.
func (s *eventServer) Shutdown() error {
	var err error
	s.closeOne.Do(func() {
		err = s.server.Shutdown(nil) //nolint:staticcheck // nil waits on the server's bounded shutdown timeout
		s.registry.Close()
		s.mcp.Close()
		_ = s.manager.Close(context.TODO())
		s.stopLogs()
		s.hub.Close()
	})
	return err
}

// streamLogsToHub installs a logger observer that publishes every daemon log
// record on the logs channel. The returned function removes the observer.
func streamLogsToHub(hub *transport.Hub) func() {
	return logger.Observe(func(level, scope, message string) {
		ev := protocol.Envelope{Channel: protocol.ChannelLogs, Topic: protocol.TopicLogLine}
		marshaled := ev.Marshal(protocol.LogLine{
			Time:    time.Now(),
			Level:   level,
			Scope:   scope,
			Message: message,
		})
		hub.Publish(&marshaled)
	})
}
