// Package daemon owns the background daemon process lifecycle: spawn,
// stop, and foreground serve over the ipc socket. The event server itself
// is supplied by the caller through ServerFactory, so this package never
// imports the app or the agent registry.
package daemon

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/bluespada/ox/internal/config"
	"github.com/bluespada/ox/internal/logger"
	"github.com/bluespada/ox/internal/network/ipc"
	"github.com/bluespada/ox/internal/pprof"
	"github.com/bluespada/ox/internal/util/resolve"
)

// Server is the event server the daemon serves in the foreground.
type Server interface {
	Serve(ctx context.Context) error
	Shutdown() error
}

// ServerFactory builds the event server on listener.
type ServerFactory func(ctx context.Context, listener net.Listener) (Server, error)

// Control actions accepted by Daemon.
const (
	Start   = "start"
	Stop    = "stop"
	Restart = "restart"
	Serve   = "serve"
	Logs    = "logs"
)

const (
	startTimeout = 5 * time.Second
	stopTimeout  = 5 * time.Second
)

var (
	// ErrUDPUnimplemented reports that udp mode is not implemented yet.
	ErrUDPUnimplemented = errors.New("daemon: udp mode is not implemented")
	// ErrInvalidMode reports an unknown daemon transport mode.
	ErrInvalidMode = errors.New("daemon: invalid daemon mode")
	// ErrRunning reports that a daemon already holds the lock.
	ErrRunning = errors.New("daemon: already running")
	// ErrNotRunning reports that no daemon pid file exists.
	ErrNotRunning = errors.New("daemon: not running")
)

var log = logger.NewScope("daemon")

// Options are the flags shared by the daemon subcommands.
type Options struct {
	Mode       string
	Port       int
	Follow     bool
	LogLevel   string
	DebugPprof int
	// Factory builds the event server for the serve action. Required for
	// Serve; unused by the control actions.
	Factory ServerFactory
	// FollowLogs follows the daemon log stream; nil is a no-op. The cli
	// package supplies the real implementation.
	FollowLogs func(ctx context.Context) error
	// PrintLogs prints the daemon log file; nil is a no-op.
	PrintLogs func() error
}

func defaults(opts *Options) (*Options, error) {
	filled := *opts
	opts = &filled
	if opts.Mode == "" {
		opts.Mode = config.DaemonIPC
	}
	switch opts.Mode {
	case config.DaemonIPC:
	case config.DaemonUDP:
		return opts, ErrUDPUnimplemented
	default:
		return opts, fmt.Errorf("%w: %q", ErrInvalidMode, opts.Mode)
	}
	if opts.Port == 0 {
		opts.Port = config.DefaultDaemonPort
	}
	if opts.Port < 1 || opts.Port > 65535 {
		return opts, fmt.Errorf("%w: port %d must be 1-65535", ErrInvalidMode, opts.Port)
	}
	if opts.DebugPprof < 0 || opts.DebugPprof > 65535 {
		return opts, fmt.Errorf("%w: pprof port %d must be 1-65535", ErrInvalidMode, opts.DebugPprof)
	}
	if opts.LogLevel == "" {
		opts.LogLevel = logger.LevelWarn.String()
	}
	level, err := logger.ParseLevel(opts.LogLevel)
	if err != nil {
		return opts, fmt.Errorf("daemon: %w", err)
	}
	opts.LogLevel = level.String()
	return opts, nil
}

// Daemon runs one daemon control action: start, stop, restart, serve, or logs.
func Daemon(ctx context.Context, action string, opts *Options) error {
	opts, err := defaults(opts)
	if err != nil {
		return err
	}
	if action != Serve {
		restoreLogs := logger.Disable()
		defer restoreLogs()
	}
	switch action {
	case Start:
		if err := start(ctx, opts); err != nil {
			return err
		}
		if opts.Follow && opts.FollowLogs != nil {
			return opts.FollowLogs(ctx)
		}
		return nil
	case Stop:
		return stop(ctx)
	case Restart:
		if err := stop(ctx); err != nil && !errors.Is(err, ErrNotRunning) {
			return err
		}
		return start(ctx, opts)
	case Serve:
		return serve(ctx, opts)
	case Logs:
		if opts.Follow && opts.FollowLogs != nil {
			return opts.FollowLogs(ctx)
		}
		if opts.PrintLogs != nil {
			return opts.PrintLogs()
		}
		return nil
	default:
		return fmt.Errorf("daemon: unknown action %q", action)
	}
}

func start(ctx context.Context, opts *Options) error {
	opts, err := defaults(opts)
	if err != nil {
		return err
	}
	resolver, err := resolve.Default()
	if err != nil {
		return err
	}
	if _, err := resolver.EnsureRuntimeDir(); err != nil {
		return err
	}
	if ping(ctx, resolver) == nil {
		log.Infof("daemon already running")
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("daemon: locate own executable: %w", err)
	}
	logFile, err := os.OpenFile(resolver.LogFile(), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("daemon: log: %w", err)
	}
	args := []string{"daemon", Serve, "--mode", opts.Mode, "--port", strconv.Itoa(opts.Port), "--log-level", opts.LogLevel}
	args = append(args, pprofArgs(opts.DebugPprof)...)
	cmd := exec.Command(exe, args...)
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	detach(cmd)
	if err := cmd.Start(); err != nil {
		_ = logFile.Close()
		return fmt.Errorf("daemon: start: %w", err)
	}
	_ = logFile.Close()
	_ = cmd.Process.Release()
	deadline := time.Now().Add(startTimeout)
	for {
		if err := ping(ctx, resolver); err == nil {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("daemon: did not accept within %s (see %s)", startTimeout, resolver.LogFile())
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func stop(ctx context.Context) error {
	resolver, err := resolve.Default()
	if err != nil {
		return err
	}
	data, err := os.ReadFile(resolver.PIDFile())
	if errors.Is(err, os.ErrNotExist) {
		return ErrNotRunning
	}
	if err != nil {
		return fmt.Errorf("daemon: read pid: %w", err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		return fmt.Errorf("daemon: invalid pid %q: %w", data, err)
	}
	process, err := os.FindProcess(pid)
	if err != nil {
		return fmt.Errorf("daemon: find process %d: %w", pid, err)
	}
	if err := stopProcess(process); err != nil {
		_ = os.Remove(resolver.PIDFile())
		if errors.Is(err, os.ErrProcessDone) {
			return ErrNotRunning
		}
		return fmt.Errorf("daemon: stop %d: %w", pid, err)
	}
	deadline := time.Now().Add(stopTimeout)
	for {
		if ping(ctx, resolver) != nil {
			if _, err := os.Stat(resolver.PIDFile()); os.IsNotExist(err) {
				return nil
			}
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("daemon: %d did not stop within %s", pid, stopTimeout)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// Ping reports whether a daemon accepts connections.
func Ping(ctx context.Context, resolver resolve.Resolver) error {
	return ping(ctx, resolver)
}

func ping(ctx context.Context, resolver resolve.Resolver) error {
	conn, err := ipc.New(resolver).Dial(ctx, "")
	if err != nil {
		return err
	}
	return conn.Close()
}

func pprofArgs(port int) []string {
	if port == 0 {
		return nil
	}
	return []string{"--debug-pprof=" + strconv.Itoa(port)}
}

// StartPprof serves net/http/pprof when port is non-zero.
func StartPprof(port int) (func(), error) {
	if port == 0 {
		return func() {}, nil
	}
	return pprof.Start(port)
}
