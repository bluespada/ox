package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"strconv"

	"github.com/containerd/ttrpc"

	"github.com/bluespada/ox/internal/network/ipc"
	"github.com/bluespada/ox/internal/transport"
	"github.com/bluespada/ox/internal/util/resolve"
)

// serveDaemon runs the headless daemon in the foreground until ctx ends or a
// termination signal arrives. It serves the event hub on the ipc socket and
// owns the daemon lock and pid file.
func serveDaemon(ctx context.Context, _ DaemonOptions) error {
	if ctx == nil {
		ctx = context.Background()
	}
	resolver, err := resolve.Default()
	if err != nil {
		return err
	}
	if _, err := resolver.EnsureRuntimeDir(); err != nil {
		return err
	}
	lock, err := acquireDaemonLock(resolver.LockFile())
	if err != nil {
		return err
	}
	if err := os.WriteFile(resolver.PIDFile(), []byte(strconv.Itoa(os.Getpid())), 0o600); err != nil {
		lock.release()
		return fmt.Errorf("app: write daemon pid: %w", err)
	}
	defer func() {
		lock.release()
		_ = os.Remove(resolver.PIDFile())
	}()

	hub := transport.New()
	defer hub.Close()
	listener, err := ipc.New(resolver).Listen("")
	if err != nil {
		return err
	}
	server, err := transport.NewServer(listener, hub)
	if err != nil {
		_ = listener.Close()
		return err
	}
	ctx, stop := signal.NotifyContext(ctx, daemonSignals()...)
	defer stop()
	serveErr := make(chan error, 1)
	go func() { serveErr <- server.Serve(ctx) }()

	var runErr error
	select {
	case <-ctx.Done():
	case runErr = <-serveErr:
		if errors.Is(runErr, ttrpc.ErrServerClosed) {
			runErr = nil
		}
	}
	shutdownErr := server.Shutdown(nil)
	if runErr != nil {
		return runErr
	}
	return shutdownErr
}
