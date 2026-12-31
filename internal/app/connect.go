package app

import (
	"context"
	"errors"
	"net"

	"github.com/bluespada/ox/internal/logger"
	"github.com/bluespada/ox/internal/network/daemon"
	"github.com/bluespada/ox/internal/network/ipc"
	"github.com/bluespada/ox/internal/transport"
	"github.com/bluespada/ox/internal/util/resolve"
)

var connectLog = logger.NewScope("app/connect")

// connection is the client-side link to the event server. Dial opens the
// first client and may start the daemon. Redial opens later clients after the
// stream drops and never starts the daemon, so a stopped daemon stays stopped.
// Cleanup releases the local services started for this run.
type connection struct {
	Dial    func(context.Context) (*transport.Client, error)
	Redial  func(context.Context) (*transport.Client, error)
	Cleanup func()
}

// dialDaemon attaches to the ipc daemon. When allowStart is set it starts the
// daemon in its own detached foreground serve process if none is listening;
// reconnect dials pass false.
func dialDaemon(ctx context.Context, opts *daemon.Options, allowStart bool) (*transport.Client, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	resolver, err := resolve.Default()
	if err != nil {
		return nil, err
	}
	if daemon.Ping(ctx, resolver) != nil {
		if !allowStart {
			return nil, daemon.ErrNotRunning
		}
		connectLog.Infof("daemon not listening, starting mode=%s port=%d", opts.Mode, opts.Port)
		if err := daemon.Daemon(ctx, daemon.Start, opts); err != nil && !errors.Is(err, daemon.ErrRunning) {
			connectLog.Warnf("start daemon: %v", err)
			return nil, err
		}
	}
	conn, err := ipc.New(resolver).Dial(ctx, "")
	if err != nil {
		connectLog.Warnf("dial socket=%s: %v", resolver.Socket(), err)
		return nil, err
	}
	connectLog.Infof("connected socket=%s", resolver.Socket())
	return transport.NewClient(conn), nil
}

// eventServerFactory builds the foreground daemon server on listener.
func eventServerFactory(ctx context.Context, listener net.Listener) (daemon.Server, error) {
	return newEventServer(ctx, listener, &Options{})
}
