package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"strconv"

	"github.com/containerd/ttrpc"

	"github.com/bluespada/ox/internal/config"
	"github.com/bluespada/ox/internal/logger"
	"github.com/bluespada/ox/internal/network/ipc"
	"github.com/bluespada/ox/internal/transport"
	"github.com/bluespada/ox/internal/util/resolve"
)

var daemonLog = logger.NewScope("app/daemon")

// serveDaemon runs the headless daemon in the foreground until ctx ends or a
// termination signal arrives. It serves the event hub on the ipc socket and
// owns the daemon lock and pid file.
func serveDaemon(ctx context.Context, opts *DaemonOptions) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if opts.LogLevel == "" {
		opts.LogLevel = logger.LevelWarn.String()
	}
	if err := logger.SetLevelString(opts.LogLevel); err != nil {
		return err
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
	stopLogStream := streamLogsToHub(hub)
	defer stopLogStream()
	if opts.Mode == "" {
		opts.Mode = config.DaemonIPC
	}
	daemonLog.Infof("serve start mode=%s port=%d", opts.Mode, opts.Port)
	cwd, err := resolveCWD("")
	if err != nil {
		return err
	}
	rt := newRuntimeService(cwd)
	defer rt.shutdown()
	pool := newAgentPool(ctx, hub, rt, Options{Model: opts.Model, Effort: opts.Effort})
	defer pool.Close()
	listener, err := ipc.New(resolver).Listen("")
	if err != nil {
		return err
	}
	daemonLog.Infof("serve listening socket=%s cwd=%s", resolver.Socket(), cwd)
	server, err := transport.NewServer(listener, hub)
	if err != nil {
		_ = listener.Close()
		return err
	}
	server.RegisterActions(pool)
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
	shutdownErr := server.Shutdown(nil) //nolint:staticcheck // nil waits on the server's bounded shutdown timeout
	daemonLog.Infof("serve stopped err=%v shutdown=%v", runErr, shutdownErr)
	if runErr != nil {
		return runErr
	}
	return shutdownErr
}
