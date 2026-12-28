package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/bluespada/ox/internal/config"
	"github.com/bluespada/ox/internal/logger"
	"github.com/bluespada/ox/internal/network/ipc"
	"github.com/bluespada/ox/internal/util/resolve"
)

// Daemon control actions accepted by Daemon.
const (
	DaemonStart   = "start"
	DaemonStop    = "stop"
	DaemonRestart = "restart"
	DaemonServe   = "serve"
	DaemonLogs    = "logs"
)

// daemonStartTimeout bounds how long a spawned daemon may take to accept.
const (
	daemonStartTimeout = 5 * time.Second
	daemonStopTimeout  = 5 * time.Second
)

var (
	// ErrDaemonUDPUnimplemented reports that udp mode is not implemented yet.
	ErrDaemonUDPUnimplemented = errors.New("app: daemon udp mode is not implemented")
	// ErrDaemonInvalidMode reports an unknown daemon transport mode.
	ErrDaemonInvalidMode = errors.New("app: invalid daemon mode")
	// ErrDaemonRunning reports that a daemon already holds the lock.
	ErrDaemonRunning = errors.New("app: daemon is already running")
	// ErrDaemonNotRunning reports that no daemon pid file exists.
	ErrDaemonNotRunning = errors.New("app: daemon is not running")
)

// DaemonOptions are the flags shared by the daemon subcommands.
type DaemonOptions struct {
	Mode       string
	Port       int
	Follow     bool
	LogLevel   string
	DebugPprof int
}

// daemonDefaults validates the transport mode and port and fills the defaults
// for any field left empty. UDP is rejected until its transport exists.
func daemonDefaults(opts *DaemonOptions) (*DaemonOptions, error) {
	filled := *opts
	opts = &filled
	if opts.Mode == "" {
		opts.Mode = config.DaemonIPC
	}
	switch opts.Mode {
	case config.DaemonIPC:
	case config.DaemonUDP:
		return opts, ErrDaemonUDPUnimplemented
	default:
		return opts, fmt.Errorf("%w: %q", ErrDaemonInvalidMode, opts.Mode)
	}
	if opts.Port == 0 {
		opts.Port = config.DefaultDaemonPort
	}
	if opts.Port < 1 || opts.Port > 65535 {
		return opts, fmt.Errorf("%w: port %d must be 1-65535", ErrDaemonInvalidMode, opts.Port)
	}
	if opts.DebugPprof < 0 || opts.DebugPprof > 65535 {
		return opts, fmt.Errorf("%w: pprof port %d must be 1-65535", ErrDaemonInvalidMode, opts.DebugPprof)
	}
	if opts.LogLevel == "" {
		opts.LogLevel = logger.LevelWarn.String()
	}
	level, err := logger.ParseLevel(opts.LogLevel)
	if err != nil {
		return opts, fmt.Errorf("app: %w", err)
	}
	opts.LogLevel = level.String()
	return opts, nil
}

// Daemon runs one daemon control action: start, stop, restart, or serve.
func Daemon(ctx context.Context, action string, opts *DaemonOptions) error {
	opts, err := daemonDefaults(opts)
	if err != nil {
		return err
	}
	if action != DaemonServe {
		restoreLogs := logger.Disable()
		defer restoreLogs()
	}
	switch action {
	case DaemonStart:
		if err := startDaemon(ctx, opts); err != nil {
			return err
		}
		if opts.Follow {
			return followDaemonLogs(ctx)
		}
		return nil
	case DaemonStop:
		return stopDaemon(ctx)
	case DaemonRestart:
		if err := stopDaemon(ctx); err != nil && !errors.Is(err, ErrDaemonNotRunning) {
			return err
		}
		return startDaemon(ctx, opts)
	case DaemonServe:
		return serveDaemon(ctx, opts)
	case DaemonLogs:
		if opts.Follow {
			return followDaemonLogs(ctx)
		}
		return printDaemonLogs()
	default:
		return fmt.Errorf("app: unknown daemon action %q", action)
	}
}

func startDaemon(ctx context.Context, opts *DaemonOptions) error {
	opts, err := daemonDefaults(opts)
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
	if pingDaemon(ctx, resolver) == nil {
		// Starting a daemon that is already serving is a no-op so callers can
		// run the start command without checking state first.
		connectLog.Infof("daemon already running")
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("app: locate own executable: %w", err)
	}
	logFile, err := os.OpenFile(resolver.LogFile(), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("app: daemon log: %w", err)
	}
	args := []string{"daemon", DaemonServe, "--mode", opts.Mode, "--port", strconv.Itoa(opts.Port), "--log-level", opts.LogLevel}
	args = append(args, daemonPprofArgs(opts.DebugPprof)...)
	cmd := exec.Command(exe, args...)
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	detachDaemon(cmd)
	if err := cmd.Start(); err != nil {
		_ = logFile.Close()
		return fmt.Errorf("app: start daemon: %w", err)
	}
	_ = logFile.Close()
	_ = cmd.Process.Release()
	deadline := time.Now().Add(daemonStartTimeout)
	for {
		if err := pingDaemon(ctx, resolver); err == nil {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("app: daemon did not accept within %s (see %s)", daemonStartTimeout, resolver.LogFile())
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func stopDaemon(ctx context.Context) error {
	resolver, err := resolve.Default()
	if err != nil {
		return err
	}
	data, err := os.ReadFile(resolver.PIDFile())
	if errors.Is(err, os.ErrNotExist) {
		return ErrDaemonNotRunning
	}
	if err != nil {
		return fmt.Errorf("app: read daemon pid: %w", err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		return fmt.Errorf("app: invalid daemon pid %q: %w", data, err)
	}
	process, err := os.FindProcess(pid)
	if err != nil {
		return fmt.Errorf("app: find daemon process %d: %w", pid, err)
	}
	if err := stopDaemonProcess(process); err != nil {
		_ = os.Remove(resolver.PIDFile())
		if errors.Is(err, os.ErrProcessDone) {
			return ErrDaemonNotRunning
		}
		return fmt.Errorf("app: stop daemon %d: %w", pid, err)
	}
	deadline := time.Now().Add(daemonStopTimeout)
	for {
		if pingDaemon(ctx, resolver) != nil {
			if _, err := os.Stat(resolver.PIDFile()); os.IsNotExist(err) {
				return nil
			}
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("app: daemon %d did not stop within %s", pid, daemonStopTimeout)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func pingDaemon(ctx context.Context, resolver resolve.Resolver) error {
	conn, err := ipc.New(resolver).Dial(ctx, "")
	if err != nil {
		return err
	}
	return conn.Close()
}
