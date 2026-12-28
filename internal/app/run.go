package app

import (
	"context"
	"fmt"
	"os"

	"github.com/bluespada/ox/internal/config"
	"github.com/bluespada/ox/internal/logger"
	"github.com/bluespada/ox/internal/network"
	"github.com/bluespada/ox/internal/transport"
	"github.com/bluespada/ox/internal/tui"
	tuistate "github.com/bluespada/ox/internal/tui/state"
)

var runLog = logger.NewScope("app/run")

func resolveCWD(cwd string) (string, error) {
	if cwd != "" {
		return cwd, nil
	}
	dir, err := os.Getwd()
	if err != nil {
		return "", fmt.Errorf("app: working directory: %w", err)
	}
	return dir, nil
}

// Run orchestrates the app services, connects the event client, and finally
// runs the TUI loop.
func (a *App) Run() error {
	restoreLogs := logger.Disable()
	defer restoreLogs()
	ctx := context.Background()
	cwd, err := resolveCWD(a.opts.CWD)
	if err != nil {
		return err
	}
	snapshot, err := config.Load(cwd)
	if err != nil {
		return err
	}
	daemon := a.opts.DaemonEnabled(snapshot.Settings)
	model, effort := a.opts.Model, a.opts.Effort
	if snapshot != nil && snapshot.Settings != nil {
		if model == "" {
			model = snapshot.Settings.DefaultModel
		}
		if effort == "" {
			effort = snapshot.Settings.DefaultEffort
		}
	}
	tuistate.UI.Set(tuistate.UIState{CWD: cwd, Model: model, Effort: effort})
	conn, err := a.wire(ctx, cwd, daemon, snapshot)
	if err != nil {
		return err
	}
	defer conn.Cleanup()
	runLog.Infof("attach cwd=%s daemon=%t", cwd, daemon)
	return tui.NewTUI(tui.Options{Config: snapshot, Dial: conn.Dial, Redial: conn.Redial, Resume: a.opts.Resume, NoSession: a.opts.NoSession}).Run()
}

// wire starts the local services when the daemon is disabled by --no-daemon
// or by settings, otherwise attaches to the daemon. The daemon dialer starts
// the daemon on first attach when no socket is listening.
func (a *App) wire(_ context.Context, cwd string, daemon bool, snapshot *config.Snapshot) (connection, error) {
	if !daemon {
		return a.wireLocal(cwd)
	}
	daemonOpts := a.daemonOptions(snapshot)
	return connection{
		Dial:    func(ctx context.Context) (*transport.Client, error) { return dialDaemon(ctx, &daemonOpts, true) },
		Redial:  func(ctx context.Context) (*transport.Client, error) { return dialDaemon(ctx, &daemonOpts, false) },
		Cleanup: func() {},
	}, nil
}

// daemonOptions maps the settings daemon mode and port plus the CLI model and
// effort onto the daemon the app spawns on first attach.
func (a *App) daemonOptions(snapshot *config.Snapshot) DaemonOptions {
	opts := DaemonOptions{Mode: config.DaemonIPC, Port: config.DefaultDaemonPort, Model: a.opts.Model, Effort: a.opts.Effort}
	if snapshot != nil && snapshot.Settings != nil {
		opts.Mode = snapshot.Settings.Daemon.Mode()
		opts.Port = snapshot.Settings.Daemon.PortValue()
	}
	return opts
}

func (a *App) wireLocal(cwd string) (connection, error) {
	rt := newRuntimeService(cwd)
	mem := network.NewMemory()
	listener, err := mem.Listen("ox")
	if err != nil {
		rt.shutdown()
		mem.Close()
		return connection{}, err
	}
	hub := transport.New()
	pool := newAgentPool(context.Background(), hub, rt, a.opts)
	server, err := transport.NewServer(listener, hub)
	if err != nil {
		pool.Close()
		hub.Close()
		_ = listener.Close()
		rt.shutdown()
		mem.Close()
		return connection{}, err
	}
	server.RegisterActions(pool)
	serveCtx, cancel := context.WithCancel(context.Background())
	go func() { _ = server.Serve(serveCtx) }()
	dial := func(ctx context.Context) (*transport.Client, error) {
		conn, err := mem.Dial(ctx, "ox")
		if err != nil {
			connectLog.Warnf("dial local: %v", err)
			return nil, err
		}
		connectLog.Infof("connected local")
		return transport.NewClient(conn), nil
	}
	cleanup := func() {
		cancel()
		_ = server.Shutdown(nil) //nolint:staticcheck // nil waits on the server's bounded shutdown timeout
		hub.Close()
		pool.Close()
		rt.shutdown()
		mem.Close()
	}
	return connection{Dial: dial, Cleanup: cleanup}, nil
}

// Shutdown releases the app's resources.
func (a *App) Shutdown() {}
