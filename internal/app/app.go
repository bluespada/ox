package app

import (
	"context"

	"github.com/bluespada/ox/internal/network/daemon"
)

// App holds one ox run.
type App struct {
	opts Options
}

// NewApp returns an app ready to Run.
func NewApp(opts *Options) *App {
	return &App{opts: *opts}
}

// Daemon runs one daemon control action with the foreground server factory
// wired in. Log following/printing stays with the caller (cli).
func Daemon(ctx context.Context, action string, opts *daemon.Options) error {
	if opts.Factory == nil {
		opts.Factory = eventServerFactory
	}
	return daemon.Daemon(ctx, action, opts)
}
