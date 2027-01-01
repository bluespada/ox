// Package shell composes the thread pane with the prompt composer.
package shell

import (
	"github.com/bluespada/ranch"

	"github.com/bluespada/ox/internal/tui/components/completion"
	"github.com/bluespada/ox/internal/tui/components/composer"
	"github.com/bluespada/ox/internal/tui/components/indicators"
	"github.com/bluespada/ox/internal/tui/components/mcp"
	"github.com/bluespada/ox/internal/tui/components/queue"
	"github.com/bluespada/ox/internal/tui/components/sessions"
	"github.com/bluespada/ox/internal/tui/components/statusline"
	"github.com/bluespada/ox/internal/tui/components/threads"
	tuistate "github.com/bluespada/ox/internal/tui/state"
)

// Shell is the main layout: transcript above, queue above indicator above the
// composer, status line last.
type Shell struct {
	Threads     *threads.Threads
	Composer    *composer.Component
	Completions *completion.Menu
	Sessions    *sessions.Picker
	MCP         *mcp.Picker
	Queue       *queue.Component
	Indicator   *indicators.Component
	Status      *statusline.Component
	Fullscreen  bool
}

// New returns a shell over the given panes.
func New(threadsPane *threads.Threads, composerPane *composer.Component) *Shell {
	return &Shell{
		Threads:     threadsPane,
		Composer:    composerPane,
		Completions: completion.NewMenu(tuistate.Completions),
		Sessions:    sessions.New(),
		MCP:         mcp.New(),
		Queue:       queue.New(),
		Indicator:   indicators.New(),
		Status:      statusline.New(),
	}
}

// Render implements ranch.Component. The indicator is mounted through a
// retained scope and the shell selects only its Active flag, so its status,
// usage, and per-second elapsed updates redraw only the indicator without
// rebuilding the shell or its children. The render path stays formatting only:
// no loops over the transcript, files, or clock.
//
// In fullscreen the completion menu and the resume picker are stacked over the
// transcript area instead of taking rows from its viewport: the transcript
// keeps the same height whether a pane is open, closed, or swapping its
// candidates, so its scroll offset never jumps.
func (s *Shell) Render() ranch.Element {
	width := max(ranch.TerminalSize().Width, 1)
	constraints := ranch.Constraints{MaxWidth: width}
	composerEl := s.Composer.Render()
	// The queue scope stays mounted on every frame so its dependency on the
	// queue store keeps getting checked while it renders nothing; hiding the
	// mount would also remove that dependency and freeze the slot. Its height
	// is zero while the queue is empty, so an empty queue still costs no row.
	queued := ranch.Use(tuistate.Queue, func(state *tuistate.QueueState) bool { return len(state.Items) > 0 })
	queueEl := ranch.Mount(s.Queue)
	// Like the queue, the indicator scope stays mounted so its dependency on
	// the indicator store survives while it renders nothing. The shell only
	// decides whether its row takes space.
	active := ranch.Use(tuistate.Indicator, func(state *tuistate.IndicatorState) bool { return state.Active })
	indicatorEl := ranch.Mount(s.Indicator)
	statusEl := ranch.Mount(s.Status)
	menuEl := s.Completions.Render()
	sessionsEl := s.Sessions.Render()
	mcpEl := s.MCP.Render()

	// In fullscreen the pickers overlay the transcript, so they contribute
	// nothing to chrome; measuring them here would resize the viewport.
	// Outside fullscreen they are ordinary rows and do count.
	chrome := composerEl.Measure(constraints).Height
	gaps := 1 // the gap between the transcript and the composer
	if queued {
		chrome += queueEl.Measure(constraints).Height
		gaps++
	}
	if active {
		chrome += indicatorEl.Measure(constraints).Height
		gaps++
	}
	// Status height is the constant statusline.Rows in both branches;
	// measuring the mounted scope here returns a stale height on the frame
	// the footer overlay appears, shrinking the viewport by one row.
	chrome += statusline.Rows
	gaps++
	viewport := 0
	if s.Fullscreen {
		viewport = max(ranch.TerminalSize().Height-chrome-gaps, 0)
	}
	s.Threads.SetViewport(viewport)

	children := []ranch.Element{s.transcriptArea(viewport, menuEl, sessionsEl, mcpEl)}
	if queued {
		children = append(children, queueEl)
	}
	if active {
		children = append(children, indicatorEl)
	}
	children = append(children, composerEl)
	if !s.Fullscreen {
		if menuEl != nil {
			children = append(children, menuEl)
		}
		if sessionsEl != nil {
			children = append(children, sessionsEl)
		}
		if mcpEl != nil {
			children = append(children, mcpEl)
		}
	}
	children = append(children, statusEl)
	return ranch.Box{
		Style:    ranch.BoxStyle{Flex: ranch.StyleFlexCol, Grow: 1, Shrink: 1, Gap: 1},
		Children: children,
	}
}

// transcriptArea renders the transcript, and in fullscreen stacks the open
// picker over it. The pickers sit inside the transcript's own box so the
// column never reserves rows for them and the transcript keeps one height
// across every menu change.
func (s *Shell) transcriptArea(viewport int, menuEl, sessionsEl, mcpEl ranch.Element) ranch.Element {
	threadsEl := s.Threads.Render()
	if !s.Fullscreen || (menuEl == nil && sessionsEl == nil && mcpEl == nil) {
		return threadsEl
	}
	overlays := []ranch.Element{threadsEl}
	// Overlays are bottom-justified inside a viewport-height box instead of
	// positioned by a Measure here: measuring a ListView during Render can
	// clamp its offset store, and a 1-row viewport change then moves the
	// transcript tail by one row (Follow pins offset = extent-viewport).
	add := func(el ranch.Element) {
		if el == nil {
			return
		}
		overlays = append(overlays, ranch.Positioned{Top: 0, Child: ranch.Box{
			Style:    ranch.BoxStyle{Flex: ranch.StyleFlexCol, Justify: ranch.JustifyEnd, Height: viewport},
			Children: []ranch.Element{el},
		}})
	}
	add(menuEl)
	add(sessionsEl)
	add(mcpEl)
	return ranch.Box{
		Style:    ranch.BoxStyle{Flex: ranch.StyleFlexCol, Grow: 1, Shrink: 1, Height: viewport},
		Children: []ranch.Element{ranch.Stack{Children: overlays}},
	}
}
