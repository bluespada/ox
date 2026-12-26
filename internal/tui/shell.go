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
	once        sync.Once
	built       map[registry.Slot][]registry.Built
	transcript  []registry.Built
	chromeBuilt []registry.Built
	chrome      int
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

// build constructs the components and the chrome slot order on first use.
func (s *Shell) build() map[registry.Slot][]registry.Built {
	s.once.Do(func() {
		s.built = s.components.Build(s.deps)
		s.transcript = s.built[registry.SlotTranscript]
		for _, slot := range registry.Slots() {
			if slot != registry.SlotTranscript {
				s.chromeBuilt = append(s.chromeBuilt, s.built[slot]...)
			}
		}
	})
	return s.built
}

// Render implements ranch.Component. Each slot is a retained For scope keyed
// by the registry name, so a component keeps its scope across frames. The
// alternate screen fills the terminal so the transcript clips inside a bounded
// viewport; inline drawing leaves the height to the content.
func (s *Shell) Render() ranch.Element {
	s.build()
	size := ranch.TerminalSize()
	inline := ranch.Use(s.store, func(st *state.State) bool { return st.Inline })

	chrome := ranch.For(s.chromeBuilt, componentKey, func(b registry.Built) ranch.Element {
		return b.Component.Render()
	})
	s.chrome = chrome.Measure(ranch.Constraints{MaxWidth: size.Width}).Height

	children := make([]ranch.Element, 0, 2)
	if len(s.transcript) > 0 {
		transcript := ranch.For(s.transcript, componentKey, func(b registry.Built) ranch.Element {
			return b.Component.Render()
		})
		if inline {
			children = append(children, transcript)
		} else {
			children = append(children, ranch.Box{
				Style:    ranch.BoxStyle{Flex: ranch.StyleFlexCol, Grow: 1, Shrink: 1},
				Children: []ranch.Element{transcript},
			})
		}
	}
	children = append(children, chrome)
	style := ranch.BoxStyle{
		Flex:  ranch.StyleFlexCol,
		Width: size.Width,
	}
	if !inline {
		style.Height = size.Height
	}
	return ranch.Box{Style: style, Children: children}
}

// componentKey keys one retained component scope by its registry name.
func componentKey(b registry.Built) string { return b.Name }

// OnKey implements ranch.KeyHandler. The focused input sees keys first; then
// each registered component that implements ranch.KeyHandler gets the key in
// slot order, and the first one that handles it wins.
func (s *Shell) OnKey(key ranch.Key) bool {
	built := s.build()
	for _, slot := range registry.Slots() {
		for _, b := range built[slot] {
			handler, ok := b.Component.(ranch.KeyHandler)
			if ok && handler.OnKey(key) {
				return true
			}
		}
	}
	return false
}
