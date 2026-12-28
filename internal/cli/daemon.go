package cli

import (
	"context"

	"github.com/bluespada/ox/internal/config"
)

// DaemonOptions are the flags shared by the daemon subcommands.
type DaemonOptions struct {
	Mode       string
	Port       int
	Follow     bool
	LogLevel   string
	DebugPprof int
}

// DaemonAction runs one parsed daemon subcommand by name.
type DaemonAction func(ctx context.Context, action string, opts DaemonOptions) error

// NewDaemonCommand builds the "ox daemon" tree with start, stop, and restart.
// Serve is the hidden foreground entry point used by a detached child.
func NewDaemonCommand(action DaemonAction) *Command {
	daemon := &Command{Use: "daemon", Short: "control the background daemon"}
	sub := func(name, short string) (*Command, *DaemonOptions) {
		opts := &DaemonOptions{}
		cmd := &Command{
			Use:   name,
			Short: short,
			RunE: func(ctx context.Context, _ *Command, _ []string) error {
				if action == nil {
					return nil
				}
				return action(ctx, name, *opts)
			},
		}
		cmd.Flags().StringVarP(&opts.Mode, "mode", "m", config.DaemonIPC, "daemon transport: ipc or udp")
		cmd.Flags().IntVarP(&opts.Port, "port", "p", config.DefaultDaemonPort, "udp listen port")
		return cmd, opts
	}
	start, startOpts := sub("start", "start the daemon")
	start.Flags().BoolVarP(&startOpts.Follow, "follow", "f", false, "start in the background and follow its logs")
	start.Flags().StringVar(&startOpts.LogLevel, "log-level", "warn", "daemon log level: debug, info, warn, error")
	start.Flags().PortVar(&startOpts.DebugPprof, "debug-pprof", DefaultDebugPprofPort, "serve net/http/pprof on 127.0.0.1:<port> (default 6060)")
	stop, _ := sub("stop", "stop the running daemon")
	restart, restartOpts := sub("restart", "restart the daemon")
	restart.Flags().PortVar(&restartOpts.DebugPprof, "debug-pprof", DefaultDebugPprofPort, "serve net/http/pprof on 127.0.0.1:<port> (default 6060)")
	logs, logsOpts := sub("logs", "show daemon logs")
	logs.Flags().BoolVarP(&logsOpts.Follow, "follow", "f", false, "follow live daemon logs")
	serve, serveOpts := sub("serve", "serve the daemon in the foreground")
	serve.Flags().StringVar(&serveOpts.LogLevel, "log-level", "warn", "daemon log level: debug, info, warn, error")
	serve.Flags().PortVar(&serveOpts.DebugPprof, "debug-pprof", DefaultDebugPprofPort, "serve net/http/pprof on 127.0.0.1:<port> (default 6060)")
	serve.Hidden = true
	daemon.AddCommand(start, stop, restart, logs, serve)
	return daemon
}
