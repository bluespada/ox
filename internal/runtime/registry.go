package runtime

import (
	"sync/atomic"

	"github.com/bluespada/ox/internal/protocol"
)

// Registry maps schema kinds to their Specs. A Registry is safe for concurrent
// use. Registering a new kind is how future QuickJS conversions are added.
//
// An immutable map hangs off an atomic pointer: Lookup and Kinds read it with
// no lock, and Register copies it and swaps in the new map. A concurrent
// reader sees either the old or the new map whole, never a torn one.
type Registry struct {
	specs atomic.Pointer[map[protocol.Kind]protocol.Spec]
}

// NewRegistry returns an empty Registry.
func NewRegistry() *Registry {
	r := &Registry{}
	empty := map[protocol.Kind]protocol.Spec{}
	r.specs.Store(&empty)
	return r
}

func (r *Registry) load() map[protocol.Kind]protocol.Spec {
	if m := r.specs.Load(); m != nil {
		return *m
	}
	return nil
}

// DefaultRegistry returns the process-wide registry seeded with the kinds the
// bundled QuickJS bridge converts.
func DefaultRegistry() *Registry {
	return defaultRegistry
}

var defaultRegistry = newDefaultRegistry()

func newDefaultRegistry() *Registry {
	r := NewRegistry()
	for _, spec := range []protocol.Spec{
		{Kind: protocol.KindNull, TypeScript: "null", Scalar: true},
		{Kind: protocol.KindBoolean, TypeScript: "boolean", Scalar: true},
		{Kind: protocol.KindNumber, TypeScript: "number", Scalar: true},
		{Kind: protocol.KindInteger, TypeScript: "number", Scalar: true},
		{Kind: protocol.KindString, TypeScript: "string", Scalar: true},
		{Kind: protocol.KindArray, TypeScript: "Array"},
		{Kind: protocol.KindObject, TypeScript: "object"},
		{Kind: protocol.KindMap, TypeScript: "Record"},
		{Kind: protocol.KindAny, TypeScript: "unknown", Scalar: true},
		{Kind: protocol.KindDate, TypeScript: "Date", Scalar: true},
		{Kind: protocol.KindBytes, TypeScript: "ArrayBuffer", Scalar: true},
		{Kind: protocol.KindBigInt, TypeScript: "bigint", Scalar: true},
		{Kind: protocol.KindFunction, TypeScript: "Function", Scalar: true},
		{Kind: protocol.KindProxy, TypeScript: "unknown", Scalar: true},
	} {
		if err := r.Register(spec); err != nil {
			panic(err)
		}
	}
	return r
}

// Register adds or replaces the spec for spec.Kind. It copies the current
// map and swaps the new one in, so a reader holding the old map is never
// written under.
func (r *Registry) Register(spec protocol.Spec) error {
	if spec.Kind == "" {
		return newError(ErrInvalidSpec, msgSpecKindRequired)
	}
	if spec.TypeScript == "" {
		return newError(ErrInvalidSpec, msgSpecTypeScript, spec.Kind)
	}
	old := r.load()
	next := make(map[protocol.Kind]protocol.Spec, len(old)+1)
	for k, v := range old {
		next[k] = v
	}
	next[spec.Kind] = spec
	r.specs.Store(&next)
	return nil
}

// Lookup returns the spec registered for kind.
func (r *Registry) Lookup(kind protocol.Kind) (protocol.Spec, bool) {
	spec, ok := r.load()[kind]
	return spec, ok
}

// Kinds returns every registered spec. Map iteration order is unspecified;
// callers that need stable output should sort the result.
func (r *Registry) Kinds() []protocol.Spec {
	specs := make([]protocol.Spec, 0, len(r.load()))
	for _, spec := range r.load() {
		specs = append(specs, spec)
	}
	return specs
}

// RegisterKind adds a kind to the default registry.
func RegisterKind(spec protocol.Spec) error {
	return defaultRegistry.Register(spec)
}
