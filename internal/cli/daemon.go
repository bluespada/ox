package cli

import (
	"context"

	"github.com/bluespada/ox/internal/config"
)

// DaemonOptions are the flags shared by the daemon subcommands.
type DaemonOptions struct {
	Mode     string
	Port     int
	Model    string
	Effort   string
	Follow   bool
	LogLevel string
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
	stop, _ := sub("stop", "stop the running daemon")
	restart, _ := sub("restart", "restart the daemon")
	logs, logsOpts := sub("logs", "show daemon logs")
	logs.Flags().BoolVarP(&logsOpts.Follow, "follow", "f", false, "follow live daemon logs")
	serve, serveOpts := sub("serve", "serve the daemon in the foreground")
	serve.Flags().StringVar(&serveOpts.Model, "model", "", "model ref for the daemon")
	serve.Flags().StringVar(&serveOpts.Effort, "effort", "", "effort level for the daemon")
	serve.Flags().StringVar(&serveOpts.LogLevel, "log-level", "warn", "daemon log level: debug, info, warn, error")
	serve.Hidden = true
	daemon.AddCommand(start, stop, restart, logs, serve)
	return daemon
}
