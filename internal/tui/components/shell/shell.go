// Package shell composes the thread pane with the prompt composer.
package shell

import (
	"github.com/bluespada/ranch"

	"github.com/bluespada/ox/internal/tui/components/completion"
	"github.com/bluespada/ox/internal/tui/components/composer"
	"github.com/bluespada/ox/internal/tui/components/indicators"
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
	chrome += statusEl.Measure(constraints).Height
	gaps++
	viewport := 0
	if s.Fullscreen {
		viewport = max(ranch.TerminalSize().Height-chrome-gaps, 0)
	}
	s.Threads.SetViewport(viewport)

	children := []ranch.Element{s.transcriptArea(viewport, constraints, menuEl, sessionsEl)}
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
func (s *Shell) transcriptArea(viewport int, constraints ranch.Constraints, menuEl, sessionsEl ranch.Element) ranch.Element {
	threadsEl := s.Threads.Render()
	if !s.Fullscreen || (menuEl == nil && sessionsEl == nil) {
		return threadsEl
	}
	overlays := []ranch.Element{threadsEl}
	add := func(el ranch.Element) {
		if el == nil {
			return
		}
		height := el.Measure(ranch.Constraints{MaxWidth: constraints.MaxWidth, MaxHeight: viewport}).Height
		overlays = append(overlays, ranch.Positioned{Top: max(viewport-height, 0), Child: el})
	}
	add(menuEl)
	add(sessionsEl)
	return ranch.Box{
		Style:    ranch.BoxStyle{Flex: ranch.StyleFlexCol, Grow: 1, Shrink: 1, Height: viewport},
		Children: []ranch.Element{ranch.Stack{Children: overlays}},
	}
}
