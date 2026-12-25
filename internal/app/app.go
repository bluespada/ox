package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"sync"
	"time"

	"github.com/bluespada/ox/internal/commands"
	"github.com/bluespada/ox/internal/config"
	"github.com/bluespada/ox/internal/core/agent"
	"github.com/bluespada/ox/internal/core/bus"
	"github.com/bluespada/ox/internal/core/sessions"
	"github.com/bluespada/ox/internal/pprof"
	"github.com/bluespada/ox/internal/providers"
	"github.com/bluespada/ox/internal/schema/events"
	"github.com/bluespada/ox/internal/schema/events/payload"
	"github.com/bluespada/ox/internal/schema/transport"
	"github.com/bluespada/ox/internal/tui"
	"github.com/bluespada/ox/internal/util/resolve"
)

// Options are the CLI settings app.Run needs.
type Options struct {
	Model     string
	Effort    string
	Models    bool
	Prompt    string
	NoSkills  bool
	NoSession bool
	NoTools   bool
	// DebugPprof is the loopback port for net/http/pprof; 0 disables it.
	DebugPprof int
}

// App holds one ox runtime: config snapshot, provider selection, session, and
// output streams.
type App struct {
	opts       Options
	cwd        string
	home       string
	nowFunc    func() time.Time
	term       *tui.Line
	out        io.Writer
	errOut     io.Writer
	bus        *bus.Bus
	httpClient *http.Client
	lookupEnv  func(string) (string, bool)
	providers  *providers.Registry
	// agentID identifies this process's agent on every payload it emits.
	agentID agent.ID

	mu       sync.RWMutex
	snapshot *config.Snapshot
	errMu    sync.Mutex

	commands *commands.Registry

	// modelMu guards selection, the /model and /effort choices for the active
	// session; empty falls back to the flags and settings.
	modelMu   sync.RWMutex
	selection *agent.SelectionStore

	storeMu      sync.Mutex
	sessionsRoot string
	history      []transport.Message

	// poolOnce guards layer, the bounded execution layer: the blocking
	// worker pool and the QuickJS slot manager.
	poolOnce sync.Once
	layer    *runtimeLayer

	// state is the process-wide registry: agents, bus, listeners.
	state *State

	// quit stops the screen loop; nil outside a running screen.
	quit func()
}

type runDeps struct {
	httpClient   *http.Client
	providers    *providers.Registry
	watcher      eventWatcher
	cwd          string
	home         string
	now          func() time.Time
	paths        *config.LayerPaths
	sessionsRoot string
	lookupEnv    func(string) (string, bool)
}

type eventWatcher interface {
	Events() <-chan *config.Snapshot
	Errors() <-chan error
	Close() error
}

// Run wires config, providers, sessions, and the stdin loop.
func Run(ctx context.Context, opts Options, in io.Reader, out, errOut io.Writer) error {
	return run(ctx, opts, in, out, errOut, &runDeps{})
}

func run(ctx context.Context, opts Options, in io.Reader, out, errOut io.Writer, deps *runDeps) error {
	if opts.Effort != "" && !config.ValidEffort(opts.Effort) {
		return fmt.Errorf("%w: %q", ErrInvalidEffort, opts.Effort)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if in == nil {
		in = os.Stdin
	}
	if out == nil {
		out = os.Stdout
	}
	if errOut == nil {
		errOut = os.Stderr
	}
	if opts.DebugPprof != 0 {
		stop, err := pprof.Start(opts.DebugPprof)
		if err != nil {
			return err
		}
		defer stop()
	}
	cwd := deps.cwd
	if cwd == "" {
		var err error
		cwd, err = os.Getwd()
		if err != nil {
			return fmt.Errorf("app: working directory: %w", err)
		}
	}
	var paths config.LayerPaths
	if deps.paths != nil {
		paths = *deps.paths
	} else {
		var err error
		paths, err = config.DefaultLayerPaths(cwd)
		if err != nil {
			return err
		}
	}
	snapshot, err := config.LoadLayers(paths)
	if err != nil {
		return err
	}
	if opts.Models {
		return listModels(out, snapshot.Models)
	}
	home := deps.home
	if home == "" {
		resolver, err := resolve.Default()
		if err != nil {
			return err
		}
		home = resolver.HomeDir()
	}
	eventBus, err := bus.New(bus.Options{})
	if err != nil {
		return err
	}
	registry := deps.providers
	if registry == nil {
		registry = providers.Default()
	}
	now := deps.now
	if now == nil {
		now = time.Now
	}
	agentID, err := agent.NewID(now(), nil)
	if err != nil {
		return err
	}
	process := NewState(eventBus)
	process.AddListener(localListener{bus: eventBus})
	a := &App{
		state:      process,
		opts:       opts,
		cwd:        cwd,
		home:       home,
		nowFunc:    deps.now,
		term:       tui.NewLine(in, out),
		out:        out,
		errOut:     errOut,
		bus:        eventBus,
		httpClient: deps.httpClient,
		lookupEnv:  deps.lookupEnv,
		providers:  registry,
		snapshot:   snapshot,
		commands:   commands.Builtin(),
		agentID:    agentID,
	}
	defer a.state.Shutdown(context.Background())
	defer a.closeRuntime()

	selected, err := a.selectCurrentModel()
	if err != nil {
		return err
	}
	if _, err := selected.streamFunc(a.providerRegistry(), a.httpClient, a.lookupEnv); err != nil {
		return err
	}
	if !opts.NoSession {
		root := deps.sessionsRoot
		if root == "" {
			var err error
			root, err = sessions.DefaultRoot()
			if err != nil {
				return err
			}
		}
		a.sessionsRoot = root
		defer a.closeStore()
	}
	if opts.Prompt != "" {
		return a.runTurn(ctx, opts.Prompt)
	}
	watcher := deps.watcher
	if watcher == nil {
		watcher, err = config.NewWatcher(paths)
		if err != nil {
			return err
		}
	}
	defer a.watch(ctx, watcher)()
	if isScreenTerminal(in, out) {
		return a.runScreen(ctx, in, out)
	}
	return a.runLoop(ctx)
}

func listModels(out io.Writer, models *config.Models) error {
	var refs []string
	if models != nil {
		for providerID, provider := range models.Providers {
			for modelID := range provider.Models {
				refs = append(refs, providerID+"/"+modelID)
			}
		}
	}
	if len(refs) == 0 {
		_, err := fmt.Fprintln(out, "models: none configured yet")
		return err
	}
	sort.Strings(refs)
	for _, ref := range refs {
		if _, err := fmt.Fprintln(out, ref); err != nil {
			return err
		}
	}
	return nil
}

func (a *App) selectCurrentModel() (selection, error) {
	return selectModel(a.currentSnapshot(), a.modelRef())
}

// contextWindow is the configured context window of the current model, or
// zero when no model is selected or the model leaves it unset.
func (a *App) contextWindow() int {
	selected, err := a.selectCurrentModel()
	if err != nil {
		return 0
	}
	return selected.model.MaxContext
}

func (a *App) currentSnapshot() *config.Snapshot {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.snapshot
}

func (a *App) setSnapshot(snapshot *config.Snapshot) {
	a.mu.Lock()
	a.snapshot = snapshot
	a.mu.Unlock()
}

func (a *App) watch(ctx context.Context, watcher eventWatcher) func() {
	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-done:
				return
			case <-ctx.Done():
				return
			case snapshot, ok := <-watcher.Events():
				if !ok {
					return
				}
				a.setSnapshot(snapshot)
				_ = a.bus.Emit(events.EventSettingChanged, payload.SettingChangedPayload{FileCwd: a.cwd})
			case err, ok := <-watcher.Errors():
				if !ok {
					return
				}
				a.errMu.Lock()
				_, _ = fmt.Fprintln(a.errOut, "ox: config:", err)
				a.errMu.Unlock()
			}
		}
	}()
	return func() {
		close(done)
		_ = watcher.Close()
		wg.Wait()
	}
}

func (a *App) runLoop(ctx context.Context) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := a.term.Prompt(); err != nil {
			return err
		}
		text, readErr := a.term.ReadLine()
		if errors.Is(readErr, io.EOF) {
			return nil
		}
		if readErr != nil {
			return readErr
		}
		if text == "" {
			continue
		}
		if err := a.runTurn(ctx, text); err != nil {
			a.errMu.Lock()
			_, writeErr := fmt.Fprintln(a.errOut, "ox:", err)
			a.errMu.Unlock()
			if writeErr != nil {
				return writeErr
			}
		}
	}
}
