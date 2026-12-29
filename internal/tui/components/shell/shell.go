// Package shell composes the thread pane with the prompt composer.
package shell

import (
	"github.com/bluespada/ranch"

	"github.com/bluespada/ox/internal/tui/components/completion"
	"github.com/bluespada/ox/internal/tui/components/composer"
	"github.com/bluespada/ox/internal/tui/components/indicators"
	"github.com/bluespada/ox/internal/tui/components/statusline"
	"github.com/bluespada/ox/internal/tui/components/threads"
	tuistate "github.com/bluespada/ox/internal/tui/state"
)

// Shell is the main layout: transcript above, indicator above the composer,
// status line last.
type Shell struct {
	Threads     *threads.Threads
	Composer    *composer.Component
	Completions *completion.Menu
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
		Indicator:   indicators.New(),
		Status:      statusline.New(),
	}
}

// Render implements ranch.Component. The indicator is mounted through a
// retained scope and the shell selects only its Active flag, so its status,
// usage, and per-second elapsed updates redraw only the indicator without
// rebuilding the shell or its children. The render path stays formatting only:
// no loops over the transcript, files, or clock.
func (s *Shell) Render() ranch.Element {
	width := max(ranch.TerminalSize().Width, 1)
	constraints := ranch.Constraints{MaxWidth: width}
	composerEl := s.Composer.Render()
	active := ranch.Use(tuistate.Indicator, func(state *tuistate.IndicatorState) bool { return state.Active })
	var indicatorEl ranch.Element
	if active {
		indicatorEl = ranch.Mount(s.Indicator)
	}
	statusEl := ranch.Mount(s.Status)
	menuEl := s.Completions.Render()
	viewport := 0
	if s.Fullscreen {
		chrome := composerEl.Measure(constraints).Height
		if indicatorEl != nil {
			chrome += indicatorEl.Measure(constraints).Height
		}
		if menuEl != nil {
			chrome += menuEl.Measure(constraints).Height
		}
		chrome += statusEl.Measure(constraints).Height
		viewport = max(ranch.TerminalSize().Height-chrome, 0)
	}
	s.Threads.SetViewport(viewport)
	children := []ranch.Element{
		s.Threads.Render(),
	}
	if indicatorEl != nil {
		children = append(children, indicatorEl)
	}
	children = append(children, composerEl)
	if menuEl != nil {
		children = append(children, menuEl)
	}
	children = append(children, statusEl)
	return ranch.Box{
		Style:    ranch.BoxStyle{Flex: ranch.StyleFlexCol, Grow: 1, Shrink: 1, Gap: 1},
		Children: children,
	}
}
