package tool

import (
	"encoding/json"

	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"
)

// RenderContext is what a registered renderer may read to draw one tool call
// row.
type RenderContext struct {
	// Colors is the active theme.
	Colors *uikit.Colors
	// Registry is the renderer registry, for a renderer that delegates to a
	// nested call's renderer.
	Registry *Registry
}

// Renderer draws the parts of a tool call row. Call returns the runs shown
// after the row's bullet; Result returns the body shown under the header when
// the row is expanded, given the call's arguments and result text. A nil hook
// falls back to the generic display name and the raw details.
type Renderer struct {
	Call   func(RenderContext, json.RawMessage) []ranch.Span
	Result func(RenderContext, json.RawMessage, string) []ranch.Element
}

// Registry maps tool names to their renderers. It is built once at startup
// and read on the render goroutine afterwards, so it carries no lock.
type Registry struct {
	renderers map[string]Renderer
}

// NewRegistry returns an empty registry.
func NewRegistry() *Registry {
	return &Registry{renderers: map[string]Renderer{}}
}

// Register installs the renderer for name, replacing an earlier one.
func (r *Registry) Register(name string, renderer Renderer) {
	if r == nil {
		return
	}
	r.renderers[name] = renderer
}

// Lookup returns the renderer registered for name.
func (r *Registry) Lookup(name string) (Renderer, bool) {
	if r == nil {
		return Renderer{}, false
	}
	renderer, ok := r.renderers[name]
	return renderer, ok
}

// Has reports whether name is a registered tool.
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
