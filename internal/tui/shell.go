package tui

import (
	"github.com/bluespada/ox/internal/tui/registry"
	"github.com/bluespada/ox/internal/tui/state"
	"github.com/bluespada/ranch"
)

// Shell lays out the components registered in registry top to bottom:
// transcript, widget, loading indicator, composer, and footer. Components are
// built once on the first frame. Shell implements ranch.Component and
// ranch.KeyHandler.
type Shell struct {
	store      *state.Store
	components *registry.Registry
	submit     func(prompt string)
	quit       func()
	built      map[registry.Slot][]ranch.Component
}

// NewShell returns a shell over store that renders the components registered
// in components. submit is handed to components that start turns.
func NewShell(store *state.Store, components *registry.Registry, submit func(prompt string), quit func()) *Shell {
	return &Shell{store: store, components: components, submit: submit, quit: quit}
}

func (s *Shell) build() map[registry.Slot][]ranch.Component {
	if s.built == nil {
		s.built = s.components.Build(registry.Deps{Store: s.store, Submit: s.submit, Quit: s.quit})
	}
	return s.built
}

// Render implements ranch.Component. The alternate screen fills the terminal
// so the transcript clips inside a bounded viewport; inline drawing leaves the
// height to the content.
func (s *Shell) Render() ranch.Element {
	size := ranch.TerminalSize()
	inline := ranch.Use(s.store, func(st *state.State) bool { return st.Inline })
	built := s.build()
	children := make([]ranch.Element, 0, len(registry.Slots))
	for _, slot := range registry.Slots {
		elements := renderSlot(built[slot])
		if len(elements) == 0 {
			continue
		}
		if slot == registry.SlotTranscript && !inline {
			children = append(children, ranch.Box{
				Style:    ranch.BoxStyle{Flex: ranch.StyleFlexCol, Grow: 1, Shrink: 1},
				Children: elements,
			})
			continue
		}
		children = append(children, elements...)
	}
	style := ranch.BoxStyle{
		Flex:  ranch.StyleFlexCol,
		Width: size.Width,
	}
	if !inline {
		style.Height = size.Height
	}
	return ranch.Box{Style: style, Children: children}
}

// renderSlot renders each component and drops elements that are nil, which
// components use to hide a slot without occupying a gap.
func renderSlot(components []ranch.Component) []ranch.Element {
	elements := make([]ranch.Element, 0, len(components))
	for _, component := range components {
		if element := component.Render(); element != nil {
			elements = append(elements, element)
		}
	}
	return elements
}

// OnKey implements ranch.KeyHandler. The focused input sees keys first; then
// each registered component that implements ranch.KeyHandler gets the key in
// slot order, and the first one that handles it wins.
func (s *Shell) OnKey(key ranch.Key) bool {
	built := s.build()
	for _, slot := range registry.Slots {
		for _, component := range built[slot] {
			handler, ok := component.(ranch.KeyHandler)
			if ok && handler.OnKey(key) {
				return true
			}
		}
	}
	return false
}
