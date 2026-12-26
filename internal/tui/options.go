package tui

import (
	"github.com/bluespada/ox/internal/config"
	"github.com/bluespada/ox/internal/core/bus"
)

// Options configures the TUI. Bus is the app event bus whose events the screen
// listens to, and Config is the loaded configuration that selects screen mode.
type Options struct {
	Bus    *bus.Bus
	Config *config.Snapshot
}
