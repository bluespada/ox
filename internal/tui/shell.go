package tui

import (
	"sync"

	"github.com/bluespada/ranch"

	"github.com/bluespada/ox/internal/tui/registry"
	"github.com/bluespada/ox/internal/tui/state"
)

// Shell lays out the components registered in registry top to bottom:
// transcript, widget, loading indicator, composer, and footer. Components are
// built once on the first Render or OnKey, so entries registered after
// NewShell still appear; after that the map is immutable. Shell implements
// ranch.Component and ranch.KeyHandler.
type Shell struct {
	store      *state.Store
	components *registry.Registry
	deps       registry.Deps
	once       sync.Once
	built      map[registry.Slot][]ranch.Component
	chrome     int
}

// NewShell returns a shell over store that renders the components registered
// in components. deps carries the callbacks handed to built components.
func NewShell(store *state.Store, components *registry.Registry, deps registry.Deps) *Shell {
	shell := &Shell{store: store, components: components}
	deps.Store = store
	deps.Chrome = func() int { return shell.chrome }
	shell.deps = deps
	return shell
}

// build constructs the components on first use.
func (s *Shell) build() map[registry.Slot][]ranch.Component {
	s.once.Do(func() { s.built = s.components.Build(s.deps) })
	return s.built
}

// Render implements ranch.Component. The alternate screen fills the terminal
// so the transcript clips inside a bounded viewport; inline drawing leaves the
// height to the content.
func (s *Shell) Render() ranch.Element {
	built := s.build()
	size := ranch.TerminalSize()
	inline := ranch.Use(s.store, func(st *state.State) bool { return st.Inline })

	// Render the slots around the transcript first and measure them, so the
	// transcript knows how many rows the chrome takes on this frame and its
	// scroll view follows the real viewport.
	chrome := 0
	below := make(map[registry.Slot][]ranch.Element)
	for _, slot := range registry.Slots() {
		if slot == registry.SlotTranscript {
			continue
		}
		elements := renderSlot(built[slot])
		if len(elements) == 0 {
			continue
		}
		below[slot] = elements
		for _, element := range elements {
			chrome += element.Measure(ranch.Constraints{MaxWidth: size.Width}).Height
		}
	}
	s.chrome = chrome

	slots := registry.Slots()
	children := make([]ranch.Element, 0, len(slots))
	for _, slot := range slots {
		var elements []ranch.Element
		if slot == registry.SlotTranscript {
			elements = renderSlot(built[slot])
		} else {
			elements = below[slot]
		}
		if len(elements) == 0 {
			continue
		}
		if slot == registry.SlotTranscript && !inline {
			// The transcript fills the space the chrome leaves, and its own
			// scroll view clips to that space.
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
		element := ranch.Mount(component)
		if element == nil {
			continue
		}
		elements = append(elements, element)
	}
	return elements
}

// OnKey implements ranch.KeyHandler. The focused input sees keys first; then
// each registered component that implements ranch.KeyHandler gets the key in
// slot order, and the first one that handles it wins.
func (s *Shell) OnKey(key ranch.Key) bool {
	built := s.build()
	for _, slot := range registry.Slots() {
		for _, component := range built[slot] {
			handler, ok := component.(ranch.KeyHandler)
			if ok && handler.OnKey(key) {
				return true
			}
		}
	}
	return false
}
