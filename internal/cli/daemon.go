package cli

import (
	"context"

	"github.com/bluespada/ox/internal/config"
)

// DaemonOptions are the flags shared by the daemon subcommands.
type DaemonOptions struct {
	Mode string
	Port int
}

// DaemonAction runs one parsed daemon subcommand by name.
type DaemonAction func(ctx context.Context, action string, opts DaemonOptions) error

// NewDaemonCommand builds the "ox daemon" tree with start, stop, and restart.
// Serve is the hidden foreground entry point used by a detached child.
func NewDaemonCommand(action DaemonAction) *Command {
	daemon := &Command{Use: "daemon", Short: "control the background daemon"}
	sub := func(name, short string) *Command {
		var opts DaemonOptions
		cmd := &Command{
			Use:   name,
			Short: short,
			RunE: func(ctx context.Context, _ *Command, _ []string) error {
				if action == nil {
					return nil
				}
				return action(ctx, name, opts)
			},
		}
		cmd.Flags().StringVarP(&opts.Mode, "mode", "m", config.DaemonIPC, "daemon transport: ipc or udp")
		cmd.Flags().IntVarP(&opts.Port, "port", "p", config.DefaultDaemonPort, "udp listen port")
		return cmd
	}
	serve := sub("serve", "serve the daemon in the foreground")
	serve.Hidden = true
	daemon.AddCommand(
		sub("start", "start the daemon"),
		sub("stop", "stop the running daemon"),
		sub("restart", "restart the daemon"),
		serve,
	)
	return daemon
}
