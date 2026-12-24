package app

import (
	"context"
	"io"
	"os"

	"golang.org/x/term"

	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"

	"github.com/bluespada/ox/internal/schema/events"
	"github.com/bluespada/ox/internal/schema/events/payload"
	"github.com/bluespada/ox/internal/tui"
	"github.com/bluespada/ox/internal/tui/state"
	tuitheme "github.com/bluespada/ox/internal/tui/theme"
)

// isScreenTerminal reports whether both streams are terminals, so the ranch
// TUI can take over input and output. Non-terminal streams keep the line loop.
func isScreenTerminal(in io.Reader, out io.Writer) bool {
	return fileIsTerminal(in) && fileIsTerminal(out)
}

func fileIsTerminal(v any) bool {
	file, ok := v.(*os.File)
	if !ok {
		return false
	}
	return term.IsTerminal(int(file.Fd()))
}

// turnTopics are the owned event names the screen subscribes to. Each carries
// payload.TurnEvent; the reducer uses Seq to restore the order the bus's
// per-name handlers can scramble.
var turnTopics = []string{
	events.EventTextDelta,
	events.EventToolCallStart,
	events.EventToolCallEnd,
	events.EventToolCallCanceled,
	events.EventTurnEnd,
	events.EventTurnCanceled,
	events.EventDone,
	events.EventError,
}

// compactionTopics are the session compaction lifecycle event names.
var compactionTopics = []string{
	events.EventSessionCompactStart,
	events.EventSessionCompactErr,
	events.EventSessionCompactResult,
	events.EventSessionCompact,
}

// runScreen runs the interactive TUI until the loop stops. fullScreenMode in
// settings selects the alternate screen; false draws inline.
func (a *App) runScreen(ctx context.Context, in io.Reader, out io.Writer) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	mode := ranch.InlineRenderer
	if snapshot := a.currentSnapshot(); snapshot != nil && snapshot.Settings.FullScreen() {
		mode = ranch.AltRenderer
	}
	var controls *turnController
	opts := tui.Options{
		Inline:   mode == ranch.InlineRenderer,
		Theme:    screenTheme(in, out),
		Commands: a.commandRegistry(),
		Complete: a.screenSources(),
		Sessions: func(tab int, query string) []state.SessionItem { return a.sessionItems(tab, query) },
		OnResume: func(id string) {
			if err := controls.ResumeSession(id); err != nil {
				controls.Note("could not resume session: " + err.Error())
			}
		},
		CWD:  a.cwd,
		Home: a.home,
		Listen: func(handler func(payload.TurnEvent)) error {
			for _, name := range turnTopics {
				if err := a.bus.On(name, func(_ context.Context, ev payload.TurnEvent) {
					handler(ev)
				}); err != nil {
					return err
				}
			}
			return nil
		},
		ListenCompaction: func(handler func(payload.CompactionPayload)) error {
			for _, name := range compactionTopics {
				if err := a.bus.On(name, func(_ context.Context, ev payload.CompactionPayload) {
					handler(ev)
				}); err != nil {
					return err
				}
			}
			return nil
		},
	}
	if selected, err := a.selectCurrentModel(); err == nil {
		opts.Status = state.Status{
			Model:  selected.providerID + "/" + selected.modelID,
			Effort: a.effort(),
		}
	}
	screen, err := tui.New(opts)
	if err != nil {
		return err
	}
	a.quit = ranch.Quit
	controls = newTurnController(ctx, a, screen.Store)
	screen.OnSubmit = controls.submit
	screen.OnFlush = controls.flush
	screen.OnCancel = controls.cancel
	// Inline drawing delegates scrolling to the terminal scrollback. Mouse
	// reporting must be off there, or wheel events are captured by the app and
	// the terminal never scrolls its own buffer.
	return screen.Run(ranch.Options{
		ScreenMode:   mode,
		In:           in,
		Out:          out,
		DisableMouse: mode == ranch.InlineRenderer,
	})
}

// screenTheme generates the TUI theme from the terminal's resolved colors.
// Streams that are not terminal files fall back to the standard ANSI palette.
func screenTheme(in io.Reader, out io.Writer) uikit.Theme {
	inFile, inOK := in.(*os.File)
	outFile, outOK := out.(*os.File)
	if !inOK || !outOK {
		return tuitheme.New(tuitheme.Terminal{})
	}
	if os.Getenv("TERM") == "dumb" || os.Getenv("NO_COLOR") != "" {
		return tuitheme.New(tuitheme.Terminal{})
	}
	return tuitheme.Detect(inFile, outFile)
}

// discardTurnOutput is the turn output for the screen. runTurnTo publishes
// every turn event on the bus, and the screen's subscription folds those into
// the store, so this output writes nothing itself.
type discardTurnOutput struct{}

func (discardTurnOutput) Text(string) error                    { return nil }
func (discardTurnOutput) Newline() error                       { return nil }
func (discardTurnOutput) ToolStart(string, string) error       { return nil }
func (discardTurnOutput) ToolEnd(string, string, string) error { return nil }
func (discardTurnOutput) ToolCancel(string) error              { return nil }
func (discardTurnOutput) Writer() io.Writer                    { return io.Discard }
