package daemon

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
	"github.com/bluespada/ox/internal/util/resolve"
)

func serve(ctx context.Context, opts *Options) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if opts.Factory == nil {
		return errors.New("daemon: serve needs a server factory")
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
	lock, err := acquireLock(resolver.LockFile())
	if err != nil {
		return err
	}
	if err := os.WriteFile(resolver.PIDFile(), []byte(strconv.Itoa(os.Getpid())), 0o600); err != nil {
		lock.release()
		return fmt.Errorf("daemon: write pid: %w", err)
	}
	defer func() {
		lock.release()
		_ = os.Remove(resolver.PIDFile())
	}()

	stopPprof, err := StartPprof(opts.DebugPprof)
	if err != nil {
		return err
	}
	defer stopPprof()

	if opts.Mode == "" {
		opts.Mode = config.DaemonIPC
	}
	log.Infof("serve start mode=%s port=%d", opts.Mode, opts.Port)
	listener, err := ipc.New(resolver).Listen("")
	if err != nil {
		return err
	}
	srv, err := opts.Factory(ctx, listener)
	if err != nil {
		_ = listener.Close()
		return err
	}
	defer func() { _ = srv.Shutdown() }()
	log.Infof("serve listening socket=%s", resolver.Socket())
	ctx, stop := signal.NotifyContext(ctx, signals()...)
	defer stop()
	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.Serve(ctx) }()

	var runErr error
	select {
	case <-ctx.Done():
	case runErr = <-serveErr:
		if errors.Is(runErr, ttrpc.ErrServerClosed) {
			runErr = nil
		}
	}
	shutdownErr := srv.Shutdown()
	log.Infof("serve stopped err=%v shutdown=%v", runErr, shutdownErr)
	if runErr != nil {
		return runErr
	}
	return shutdownErr
}
