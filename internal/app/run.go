package app

import (
	"context"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/bluespada/ox/internal/config"
	"github.com/bluespada/ox/internal/logger"
	"github.com/bluespada/ox/internal/network"
	"github.com/bluespada/ox/internal/network/daemon"
	"github.com/bluespada/ox/internal/pprof"
	"github.com/bluespada/ox/internal/protocol"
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

func startPprof(port int) (func(), error) {
	if port == 0 {
		return func() {}, nil
	}
	return pprof.Start(port)
}

// Run orchestrates the app services, connects the event client, and finally
// runs the TUI loop.
func (a *App) Run() error {
	restoreLogs := logger.Disable()
	defer restoreLogs()
	stopPprof, err := startPprof(a.opts.DebugPprof)
	if err != nil {
		return err
	}
	defer stopPprof()
	ctx := context.Background()
	cwd, err := resolveCWD(a.opts.CWD)
	if err != nil {
		return err
	}
	a.opts.CWD = cwd
	snapshot, err := config.Load(cwd)
	if err != nil {
		return err
	}
	daemonOn := a.opts.DaemonEnabled(snapshot.Settings)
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
	conn, err := a.wire(ctx, cwd, daemonOn, snapshot)
	if err != nil {
		return err
	}
	defer conn.Cleanup()
	if a.opts.Models {
		return printModels(ctx, conn, cwd, a.opts.NoSession, os.Stdout)
	}
	runLog.Infof("attach cwd=%s daemon=%t", cwd, daemonOn)
	return tui.NewTUI(&tui.Options{
		Config:    snapshot,
		Dial:      conn.Dial,
		Redial:    conn.Redial,
		ResumeID:  a.opts.ResumeID,
		NoSession: a.opts.NoSession,
		Model:     a.opts.Model,
		Effort:    a.opts.Effort,
	}).Run()
}

// printModels asks the server for the configured models and prints each ref
// with the effort levels it restricts to.
func printModels(ctx context.Context, conn connection, cwd string, noSession bool, w io.Writer) error {
	client, err := conn.Dial(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = client.Close() }()
	ref, err := client.NewAgent(ctx, "", "", cwd, false, noSession)
	if err != nil {
		return err
	}
	models, err := client.Models(ctx, ref.SessionID, "")
	if err != nil {
		return err
	}
	for _, info := range models {
		line := info.Ref
		if !slices.Equal(info.Efforts, protocol.EffortLevels) && len(info.Efforts) > 0 {
			line += " (" + strings.Join(info.Efforts, ",") + ")"
		}
		fmt.Fprintln(w, line)
	}
	return nil
}

// wire starts the local services when the daemon is disabled by --no-daemon
// or by settings, otherwise attaches to the daemon.
func (a *App) wire(_ context.Context, _ string, daemonOn bool, snapshot *config.Snapshot) (connection, error) {
	if !daemonOn {
		return a.wireLocal()
	}
	daemonOpts := a.daemonOptions(snapshot)
	return connection{
		Dial:    func(ctx context.Context) (*transport.Client, error) { return dialDaemon(ctx, &daemonOpts, true) },
		Redial:  func(ctx context.Context) (*transport.Client, error) { return dialDaemon(ctx, &daemonOpts, false) },
		Cleanup: func() {},
	}, nil
}

// daemonOptions maps the settings daemon mode and port onto the daemon the
// app spawns on first attach.
func (a *App) daemonOptions(snapshot *config.Snapshot) daemon.Options {
	opts := daemon.Options{Mode: config.DaemonIPC, Port: config.DefaultDaemonPort, Factory: eventServerFactory}
	if snapshot != nil && snapshot.Settings != nil {
		opts.Mode = snapshot.Settings.Daemon.Mode()
		opts.Port = snapshot.Settings.Daemon.PortValue()
	}
	return opts
}

// DaemonOptionsFromSnapshot exposes daemonOptions for tests and the cli
// wiring that needs the same mapping.
func (a *App) DaemonOptionsFromSnapshot(snapshot *config.Snapshot) daemon.Options {
	return a.daemonOptions(snapshot)
}

func (a *App) wireLocal() (connection, error) {
	mem := network.NewMemory()
	listener, err := mem.Listen("ox")
	if err != nil {
		mem.Close()
		return connection{}, err
	}
	srv, err := newEventServer(context.Background(), listener, &a.opts)
	if err != nil {
		_ = listener.Close()
		mem.Close()
		return connection{}, err
	}
	go func() { _ = srv.Serve(context.Background()) }()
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
		_ = srv.Shutdown()
		mem.Close()
	}
	return connection{Dial: dial, Cleanup: cleanup}, nil
}

// Shutdown releases the app's resources.
func (a *App) Shutdown() {}
