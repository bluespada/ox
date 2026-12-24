// Package tui is the ranch-based screen for ox. App initializes the store, the
// component registry, and the Shell that lays them out.
package tui

import (
	"errors"

	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"
	"github.com/bluespada/ranch-ui-kit/themes"

	"github.com/bluespada/ox/internal/commands"
	"github.com/bluespada/ox/internal/schema/events/payload"
	"github.com/bluespada/ox/internal/tui/complete"
	"github.com/bluespada/ox/internal/tui/native"
	"github.com/bluespada/ox/internal/tui/registry"
	"github.com/bluespada/ox/internal/tui/state"
	tuitheme "github.com/bluespada/ox/internal/tui/theme"
)

// Options configures New.
type Options struct {
	// Inline draws the screen inline instead of on the alternate screen, so
	// the transcript keeps its natural height.
	Inline bool
	// Status seeds the status bar.
	Status state.Status
	// OnSubmit receives a submitted prompt. The controller decides whether it
	// starts a turn or queues it as steering while a turn runs.
	OnSubmit func(prompt string)
	// OnFlush returns every queued message to restore to the draft.
	OnFlush func() (string, bool)
	// OnCancel stops the running turn.
	OnCancel func()
	// Theme is the active theme. Nil uses the theme generated from the
	// terminal colors.
	Theme uikit.Theme
	// Commands supplies the slash commands the composer completes and
	// submits run. Nil offers none.
	Commands *commands.Registry
	// Complete supplies the /command, @file, and $skill sources the composer
	// completes from. A zero value disables the completion menu.
	Complete complete.Sources
	// Sessions lists the resumable sessions for the picker's tab and query.
	Sessions func(tab int, query string) []state.SessionItem
	// OnResume receives the session ID chosen in the picker.
	OnResume func(id string)
	// Listen attaches handler to the event bus. The screen applies every
	// turn event through it instead of being written to directly; nil
	// leaves the screen driven only by its own actions.
	Listen func(handler func(payload.TurnEvent)) error
	// ListenCompaction attaches handler to the bus for session compaction
	// lifecycle events. Nil leaves compactions invisible to the screen.
	ListenCompaction func(handler func(payload.CompactionPayload)) error
	// CWD is the workspace path the status line shows on its first row,
	// abbreviated under Home to ~.
	CWD string
	// Home is the home directory CWD is abbreviated against.
	Home string
}

// ErrNoListener reports a Listen callback that could not be attached.
var ErrNoListener = errors.New("tui: listen failed")

// App is the TUI application. It owns the store and the component registry,
// and renders the Shell. OnSubmit hands a prompt to the agent runtime; the
// runtime streams back as bus events that the Listen subscription folds into
// the store. With OnSubmit nil the screen echoes the prompt so it runs
// standalone.
type App struct {
	Store      *state.Store
	OnSubmit   func(prompt string)
	OnFlush    func() (string, bool)
	OnCancel   func()
	Components *registry.Registry

	theme uikit.Theme
	shell *Shell

	// quit stops the runtime; tests replace it to observe the request.
	quit func()
}

// New builds the app: a store seeded from opts, the built-in components
// registered, and the shell wired to the store.
func New(opts Options) (*App, error) {
	store := state.New(state.State{Inline: opts.Inline, Status: opts.Status})
	if opts.Commands != nil {
		opts.Complete.Commands = opts.Commands.Completions()
	}
	active := opts.Theme
	if active == nil {
		active = tuitheme.New(tuitheme.Terminal{})
	}
	app := &App{
		Store:      store,
		OnSubmit:   opts.OnSubmit,
		OnFlush:    opts.OnFlush,
		OnCancel:   opts.OnCancel,
		Components: registry.New(),
		theme:      active,
		quit:       func() { ranch.Quit() },
	}
	if app.quit == nil {
		app.quit = func() { ranch.Quit() }
	}
	if err := native.Register(app.Components); err != nil {
		return nil, err
	}
	app.shell = NewShell(store, app.Components, registry.Deps{
		Complete: opts.Complete,
		Sessions: opts.Sessions,
		OnResume: opts.OnResume,
		Submit:   app.submit,
		Flush:    app.flush,
		Cancel:   app.cancel,
		CWD:      opts.CWD,
		Home:     opts.Home,
		Quit: func() {
			if app.quit != nil {
				app.quit()
				return
			}
			ranch.Quit()
		},
	})
	if opts.Listen != nil || opts.ListenCompaction != nil {
		reducer := state.NewReducer(store)
		if opts.Listen != nil {
			if err := opts.Listen(reducer.Apply); err != nil {
				return nil, errors.Join(ErrNoListener, err)
			}
		}
		if opts.ListenCompaction != nil {
			if err := opts.ListenCompaction(reducer.ApplyCompaction); err != nil {
				return nil, errors.Join(ErrNoListener, err)
			}
		}
	}
	return app, nil
}

func (a *App) submit(prompt string) {
	if a.OnSubmit != nil {
		a.OnSubmit(prompt)
		return
	}
	state.Submit(a.Store, prompt)
	state.AssistantDelta(a.Store, "echo: "+prompt)
	state.FinishTurn(a.Store, "")
}

func (a *App) flush() (string, bool) {
	if a.OnFlush == nil {
		return "", false
	}
	return a.OnFlush()
}

func (a *App) cancel() {
	if a.OnCancel != nil {
		a.OnCancel()
	}
}

// Render implements ranch.Component.
func (a *App) Render() ranch.Element { return a.shell.Render() }

// OnKey implements ranch.KeyHandler.
func (a *App) OnKey(key ranch.Key) bool { return a.shell.OnKey(key) }

// Screen wraps the app in the MaterialKit provider. The generated theme comes
// first so it is active at startup; the built-in themes follow it for later
// switching.
func (a *App) Screen() (*uikit.Provider, error) {
	all := themes.All()
	list := make([]uikit.Theme, 0, len(all)+1)
	list = append(list, a.theme)
	for _, builtin := range all {
		if builtin.Name() == a.theme.Name() {
			continue
		}
		list = append(list, builtin)
	}
	return uikit.MaterialKit(a, uikit.Options{Themes: list})
}

// Run starts the app on a new runtime and blocks until the loop stops. Ranch
// never exits on Control-C; the composer decides: it clears the draft, quits
// when the draft is empty and no turn is busy, and ignores it otherwise.
func (a *App) Run(opts ranch.Options) error {
	opts.DisableCtrlCExit = true
	provider, err := a.Screen()
	if err != nil {
		return err
	}
	runtime, err := ranch.New(opts)
	if err != nil {
		return err
	}
	defer func() { _ = runtime.Close() }()
	return runtime.Render(provider)
}
