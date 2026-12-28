package tui

import (
	"context"

	"github.com/bluespada/ox/internal/config"
	"github.com/bluespada/ox/internal/transport"
)

// Options configures the TUI. Client is the connection to the app's event
// server: it subscribes to channels for events and sends actions back. Dial
// opens the first connection when Client is nil. Redial opens fresh
// connections after the stream drops, so the client reconnects on its own;
// when nil it falls back to Dial. Resume attaches to an existing agent in the
// server's pool instead of creating a new agent for this run. Model and Effort
// are the CLI selection sent to the session once through the SetModel action;
// empty leaves the configured default. Config is the loaded configuration that
// selects screen mode.
type Options struct {
	Client    *transport.Client
	Dial      func(context.Context) (*transport.Client, error)
	Redial    func(context.Context) (*transport.Client, error)
	ResumeID  string
	NoSession bool
	Model     string
	Effort    string
	Config    *config.Snapshot
}
