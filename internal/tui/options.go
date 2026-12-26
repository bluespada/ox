package tui

import (
	"github.com/bluespada/ox/internal/config"
	"github.com/bluespada/ox/internal/transport"
)

// Options configures the TUI. Client is the connection to the app's event
// server: it subscribes to channels for events and sends actions back. Config
// is the loaded configuration that selects screen mode.
type Options struct {
	Client *transport.Client
	Config *config.Snapshot
}
