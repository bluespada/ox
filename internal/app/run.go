package app

import (
	"context"
	"fmt"
	"os"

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
	tuistate.UI.Set(tuistate.UIState{CWD: cwd, Model: a.opts.Model, Effort: a.opts.Effort})
	conn, err := a.wire(ctx, cwd)
	if err != nil {
		return err
	}
	defer conn.Cleanup()
	runLog.Infof("attach cwd=%s daemon=%t", cwd, !a.opts.NoDaemon)
	return tui.NewTUI(tui.Options{Dial: conn.Dial, Redial: conn.Redial}).Run()
}

// wire starts the local services when --no-daemon is set, otherwise attaches
// to the daemon.
func (a *App) wire(_ context.Context, cwd string) (connection, error) {
	if !a.opts.NoDaemon {
		return connection{
			Dial:    func(ctx context.Context) (*transport.Client, error) { return dialDaemon(ctx, a.opts, true) },
			Redial:  func(ctx context.Context) (*transport.Client, error) { return dialDaemon(ctx, a.opts, false) },
			Cleanup: func() {},
		}, nil
	}
	return a.wireLocal(cwd)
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
	agents, err := startAgentService(context.Background(), hub, rt, a.opts)
	if err != nil {
		hub.Close()
		_ = listener.Close()
		rt.shutdown()
		mem.Close()
		return connection{}, err
	}
	server, err := transport.NewServer(listener, hub)
	if err != nil {
		agents.Close()
		hub.Close()
		_ = listener.Close()
		rt.shutdown()
		mem.Close()
		return connection{}, err
	}
	server.RegisterActions(agents)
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
		_ = server.Shutdown(nil)
		hub.Close()
		agents.Close()
		rt.shutdown()
		mem.Close()
	}
	return connection{Dial: dial, Cleanup: cleanup}, nil
}

// Shutdown releases the app's resources.
func (a *App) Shutdown() {}
