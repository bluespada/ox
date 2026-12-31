package tool

import (
	"encoding/json"

	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"

	"github.com/bluespada/ox/internal/tools"
)

// Renderer is the presentation a tool definition carries.
type Renderer = tools.Renderer

// Registry maps tool names to the renderers their definitions carry. It is
// built once at startup and read on the render goroutine afterwards, so it
// carries no lock.
//
// A tool ships its own renderer: register the FunctionDefinition the tool
// returns and the row draws through its RenderCall, RenderResult, and
// RenderMeta. A tool that ships none still gets a row: its display name and
// raw arguments.
type Registry struct {
	renderers map[string]Renderer
}

// NewRegistry returns an empty registry.
func NewRegistry() *Registry {
	return &Registry{renderers: map[string]Renderer{}}
}

// Register installs a tool definition's renderers under its name.
func (r *Registry) Register(definition tools.FunctionDefinition) {
	if r == nil || definition.Name == "" {
		return
	}
	r.renderers[definition.Name] = Renderer{
		Call:   definition.RenderCall,
		Result: definition.RenderResult,
		Meta:   definition.RenderMeta,
	}
}

// RegisterRenderer installs renderers for a name directly, for a presentation
// that is not a tool definition of its own, such as the codemode row.
func (r *Registry) RegisterRenderer(name string, renderer Renderer) {
	if r == nil {
		return
	}
	r.renderers[name] = renderer
}

// Lookup returns the renderers registered for name.
func (r *Registry) Lookup(name string) (Renderer, bool) {
	if r == nil {
		return Renderer{}, false
	}
	renderer, ok := r.renderers[name]
	return renderer, ok
}

// Has reports whether name has a registered renderer.
func (r *Registry) Has(name string) bool {
	_, ok := r.Lookup(name)
	return ok
}

// DefaultRegistry returns the renderers for the built-in tools. It is built
// once on first use and never mutated afterwards.
func DefaultRegistry() *Registry {
	return defaultRegistry
}

var defaultRegistry = buildDefaultRegistry()

func buildDefaultRegistry() *Registry {
	registry := NewRegistry()
	registerBuiltin(registry)
	return registry
}

// View builds the view a tool renderer reads from the active theme.
func View(colors *uikit.Colors) tools.View {
	return tools.View{Colors: colors}
}

// callSpansFor draws one call through its registered renderer, falling back
// to the display name.
func callSpansFor(registry *Registry, colors *uikit.Colors, name, args string) []ranch.Span {
	view := View(colors)
	if renderer, ok := registry.Lookup(name); ok && renderer.Call != nil {
		if spans := renderer.Call(view, json.RawMessage(args)); len(spans) > 0 {
			return spans
		}
	}
	if name == "" {
		return []ranch.Span{{Text: "Tool", Style: ranch.TextStyle{Color: colors.Foreground, Bold: true}}}
	}
	return []ranch.Span{{Text: DisplayCall(name), Style: ranch.TextStyle{Color: colors.Foreground, Bold: true}}}
}
