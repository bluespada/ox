package app

import "github.com/bluespada/ox/internal/tui"

// Run starts the TUI and blocks in the ranch loop.
func (a *App) Run() error {
	return tui.NewTUI(tui.Options{}).Run()
}

// Shutdown releases the app's resources.
func (a *App) Shutdown() {}
