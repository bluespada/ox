// Package shell composes the thread pane with the prompt composer.
package shell

import (
	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"

	"github.com/bluespada/ox/internal/tui/components/composer"
	"github.com/bluespada/ox/internal/tui/components/statusline"
	"github.com/bluespada/ox/internal/tui/components/threads"
)

// Shell is the main layout: transcript above, composer below, status line last.
type Shell struct {
	Threads  *threads.Threads
	Composer *composer.Component
	Status   *statusline.Component
}

// New returns a shell over the given panes.
func New(threadsPane *threads.Threads, composerPane *composer.Component) *Shell {
	return &Shell{
		Threads:  threadsPane,
		Composer: composerPane,
		Status:   statusline.New(),
	}
}

// Render implements ranch.Component.
func (s *Shell) Render() ranch.Element {
	colors := uikit.UseColors()
	children := []ranch.Element{
		s.Threads.Render(),
		ranch.Separator{Color: colors.BorderSubtle},
		s.Composer.Render(),
	}
	if status := s.Status.Render(); status != nil {
		children = append(children, status)
	}
	return ranch.Box{
		Style:    ranch.BoxStyle{Flex: ranch.StyleFlexCol, Grow: 1, Shrink: 1},
		Children: children,
	}
}
