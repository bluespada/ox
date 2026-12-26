// Package tui is the plain stdio screen: a line terminal for the input loop
// and a basic ranch component drawing the stored output and input.
package tui

import (
	"github.com/bluespada/ranch"

	"github.com/bluespada/ox/internal/config"
	"github.com/bluespada/ox/internal/transport"
	"github.com/bluespada/ox/internal/tui/state"
)

// App is the basic ranch component.
type App struct {
	State  state.AppState
	Client *transport.Client
	Config *config.Snapshot
}

// NewTUI returns an empty app over its own state, the server connection, and
// the loaded configuration.
func NewTUI(opts Options) *App {
	return &App{Client: opts.Client, Config: opts.Config}
}

// Render implements ranch.Component.
func (a *App) Render() ranch.Element {
	return ranch.Box{}
}

// Run starts the ranch runtime and blocks until the loop stops. The loaded
// configuration selects the alternate screen or inline drawing.
func (a *App) Run() error {
	mode := ranch.InlineRenderer
	if a.Config != nil && a.Config.Settings.FullScreen() {
		mode = ranch.AltRenderer
	}
	runtime, err := ranch.New(ranch.Options{ScreenMode: mode})
	if err != nil {
		return err
	}
	defer func() { _ = runtime.Close() }()
	return runtime.Render(a)
}
