// Package tui is the stdio client screen: a ranch app laying out the thread
// transcript, prompt composer, and status line over the app's global state.
package tui

import (
	"context"
	"fmt"
	"io"
	"os"
	"sync/atomic"
	"time"

	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"
	"github.com/bluespada/ranch-ui-kit/themes"

	"github.com/bluespada/ox/internal/config"
	"github.com/bluespada/ox/internal/logger"
	"github.com/bluespada/ox/internal/protocol"
	"github.com/bluespada/ox/internal/transport"
	"github.com/bluespada/ox/internal/tui/components/completion"
	"github.com/bluespada/ox/internal/tui/components/composer"
	"github.com/bluespada/ox/internal/tui/components/indicators"
	"github.com/bluespada/ox/internal/tui/components/shell"
	"github.com/bluespada/ox/internal/tui/components/threads"
	tuistate "github.com/bluespada/ox/internal/tui/state"
)

// App is the ranch component for one ox screen.
type App struct {
	Client        *transport.Client
	Config        *config.Snapshot
	Threads       *threads.Threads
	Composer      *composer.Component
	shell         *shell.Shell
	dial          func(context.Context) (*transport.Client, error)
	redial        func(context.Context) (*transport.Client, error)
	resumeID      string
	noSession     bool
	initialModel  string
	initialEffort string
	selectionSent bool
	conn          *ranch.Store[tuistate.ClientState]
	attachToken   chan struct{}
	restart       chan struct{}
	completions   *completion.Registry
	skills        *ranch.Store[[]completion.Item]
	mentions      *ranch.Store[mentionState]
	mentionSeq    atomic.Uint64
	models        *ranch.Store[[]protocol.ModelInfo]
	efforts       *ranch.Store[effortState]
	effortSeq     atomic.Uint64
	sessionsSeq   atomic.Uint64
	mcpSeq        atomic.Uint64

	indicatorCancel context.CancelFunc

	// escClosedAt is when an Esc press last changed overlay state: closed a
	// pane or moved a page. A repeat of that Esc inside escGracePeriod is the
	// same physical press delivered twice by the terminal, so it is swallowed.
	// Owned by handleKey.
	escClosedAt time.Time
}

// indicatorTick is how often the indicator's elapsed clock advances.
const indicatorTick = time.Second

// OnMount implements ranch.Mounted. The kit provider forwards the root
// lifecycle, so this starts the indicator clock worker the first time the
// screen comes up.
func (a *App) OnMount() {
	ctx, cancel := context.WithCancel(context.Background())
	a.indicatorCancel = cancel
	ranch.Go(func() { a.tickIndicator(ctx) })
}

// OnUnmount implements ranch.Unmounted and stops the indicator clock worker.
func (a *App) OnUnmount() {
	if a.indicatorCancel != nil {
		a.indicatorCancel()
		a.indicatorCancel = nil
	}
}

// tickIndicator advances the indicator's elapsed field once per second while a
// turn runs, so Render only formats stored state and never reads the clock.
func (a *App) tickIndicator(ctx context.Context) {
	ticker := time.NewTicker(indicatorTick)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			indicators.Tick()
		}
	}
}

// NewTUI returns a screen over its own local components and the server
// connection it was given.
func NewTUI(opts *Options) *App {
	threadsPane := threads.New()
	composerPane := composer.New()
	shellPane := shell.New(threadsPane, composerPane)
	if opts.Config != nil {
		shellPane.Fullscreen = opts.Config.Settings.FullScreen()
	}
	skills := ranch.NewStore([]completion.Item(nil))
	mentions := ranch.NewStore(mentionState{})
	models := ranch.NewStore([]protocol.ModelInfo(nil))
	efforts := ranch.NewStore(effortState{})
	app := &App{
		Client:        opts.Client,
		Config:        opts.Config,
		Threads:       threadsPane,
		Composer:      composerPane,
		shell:         shellPane,
		dial:          opts.Dial,
		redial:        opts.Redial,
		resumeID:      opts.ResumeID,
		noSession:     opts.NoSession,
		initialModel:  opts.Model,
		initialEffort: opts.Effort,
		conn:          tuistate.NewClientState(),
		attachToken:   make(chan struct{}, 1),
		restart:       make(chan struct{}, 1),
		completions:   newCompletionRegistry(skills, mentions, models, efforts),
		skills:        skills,
		mentions:      mentions,
		models:        models,
		efforts:       efforts,
	}
	app.attachToken <- struct{}{}
	shellPane.Sessions.OnTab = app.switchResumeTab
	composerPane.OnSubmit = app.submit
	composerPane.OnKey = app.handleKey
	composerPane.OnQuery = app.queryCompletions
	skills.Subscribe(func() {
		app.queryCompletions(app.Composer.Draft(), app.Composer.Cursor())
	})
	mentions.Subscribe(func() {
		app.queryCompletions(app.Composer.Draft(), app.Composer.Cursor())
	})
	models.Subscribe(func() {
		app.queryCompletions(app.Composer.Draft(), app.Composer.Cursor())
	})
	efforts.Subscribe(func() {
		app.queryCompletions(app.Composer.Draft(), app.Composer.Cursor())
	})
	return app
}

// Render implements ranch.Component.
func (a *App) Render() ranch.Element {
	screen := a.shell.Render()
	if a.Config != nil && a.Config.Settings.FullScreen() {
		size := ranch.TerminalSize()
		return ranch.Box{
			Style:    ranch.BoxStyle{Flex: ranch.StyleFlexCol, Width: size.Width, Height: size.Height},
			Children: []ranch.Element{screen},
		}
	}
	return screen
}

// Run starts the ranch runtime and blocks until the loop stops. The loaded
// configuration selects the alternate screen or inline drawing.
func (a *App) Run() error {
	fullscreen := a.Config != nil && a.Config.Settings.FullScreen()
	runtime, err := ranch.New(renderOptions(fullscreen))
	if err != nil {
		return err
	}
	defer func() { _ = runtime.Close() }()
	provider, err := uikit.MaterialKit(a, uikit.Options{Themes: themes.All(), DefaultTheme: a.theme()})
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer a.closeClient()
	defer cancel()
	if a.Client == nil && a.dial != nil {
		client, err := a.dial(ctx)
		if err != nil {
			return err
		}
		a.setClient(client)
	} else if a.Client != nil {
		a.setClient(a.Client)
	}
	if a.currentClient() != nil {
		if err := a.attach(ctx); err != nil {
			return err
		}
		a.subscribe(ctx)
	}
	restoreLogs := logger.Disable()
	defer restoreLogs()
	runErr := runtime.Render(provider)
	_ = runtime.Close()
	a.printResumeHint(os.Stdout)
	return runErr
}

// resumeHint is the banner printed after the screen closes. Only a durable
// session can be resumed, and the session ID is the only identity.
func (a *App) resumeHint() string {
	if id := a.sessionID(); id != "" {
		return "to resume this session:\nox --resume " + id
	}
	return ""
}

func (a *App) printResumeHint(w io.Writer) {
	if hint := a.resumeHint(); hint != "" {
		fmt.Fprintln(w, hint)
	}
}

// theme returns the configured default theme name, or "" for the kit default.
func (a *App) theme() string {
	if a.Config == nil {
		return ""
	}
	return a.Config.Settings.Theme()
}

// renderOptions maps the screen mode to ranch options. Inline drawing sits in
// the terminal scrollback where mouse reporting only steals text selection,
// so mouse is disabled there and left on for the alternate screen. Debug is
// enabled by OX_DEBUG=1 so a recovered panic prints its report after the
// terminal restores.
func renderOptions(fullscreen bool) ranch.Options {
	debug := os.Getenv("OX_DEBUG") == "1"
	if fullscreen {
		return ranch.Options{ScreenMode: ranch.AltRenderer, Debug: debug}
	}
	return ranch.Options{ScreenMode: ranch.InlineRenderer, DisableMouse: true, Debug: debug}
}
