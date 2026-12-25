package runtime

import (
	"sync/atomic"

	schemaruntime "github.com/bluespada/ox/internal/schema/runtime"
)

// Registry maps schema kinds to their Specs. A Registry is safe for concurrent
// use. Registering a new kind is how future QuickJS conversions are added.
//
// An immutable map hangs off an atomic pointer: Lookup and Kinds read it with
// no lock, and Register copies it and swaps in the new map. A concurrent
// reader sees either the old or the new map whole, never a torn one.
type Registry struct {
	specs atomic.Pointer[map[schemaruntime.Kind]schemaruntime.Spec]
}

// NewRegistry returns an empty Registry.
func NewRegistry() *Registry {
	r := &Registry{}
	empty := map[schemaruntime.Kind]schemaruntime.Spec{}
	r.specs.Store(&empty)
	return r
}

func (r *Registry) load() map[schemaruntime.Kind]schemaruntime.Spec {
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
	for _, spec := range []schemaruntime.Spec{
		{Kind: schemaruntime.KindNull, TypeScript: "null", Scalar: true},
		{Kind: schemaruntime.KindBoolean, TypeScript: "boolean", Scalar: true},
		{Kind: schemaruntime.KindNumber, TypeScript: "number", Scalar: true},
		{Kind: schemaruntime.KindInteger, TypeScript: "number", Scalar: true},
		{Kind: schemaruntime.KindString, TypeScript: "string", Scalar: true},
		{Kind: schemaruntime.KindArray, TypeScript: "Array"},
		{Kind: schemaruntime.KindObject, TypeScript: "object"},
		{Kind: schemaruntime.KindMap, TypeScript: "Record"},
		{Kind: schemaruntime.KindAny, TypeScript: "unknown", Scalar: true},
		{Kind: schemaruntime.KindDate, TypeScript: "Date", Scalar: true},
		{Kind: schemaruntime.KindBytes, TypeScript: "ArrayBuffer", Scalar: true},
		{Kind: schemaruntime.KindBigInt, TypeScript: "bigint", Scalar: true},
		{Kind: schemaruntime.KindFunction, TypeScript: "Function", Scalar: true},
		{Kind: schemaruntime.KindProxy, TypeScript: "unknown", Scalar: true},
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
func (r *Registry) Register(spec schemaruntime.Spec) error {
	if spec.Kind == "" {
		return newError(ErrInvalidSpec, msgSpecKindRequired)
	}
	if spec.TypeScript == "" {
		return newError(ErrInvalidSpec, msgSpecTypeScript, spec.Kind)
	}
	old := r.load()
	next := make(map[schemaruntime.Kind]schemaruntime.Spec, len(old)+1)
	for k, v := range old {
		next[k] = v
	}
	next[spec.Kind] = spec
	r.specs.Store(&next)
	return nil
}

// Lookup returns the spec registered for kind.
func (r *Registry) Lookup(kind schemaruntime.Kind) (schemaruntime.Spec, bool) {
	spec, ok := r.load()[kind]
	return spec, ok
}

// Kinds returns every registered spec. Map iteration order is unspecified;
// callers that need stable output should sort the result.
func (r *Registry) Kinds() []schemaruntime.Spec {
	specs := make([]schemaruntime.Spec, 0, len(r.load()))
	for _, spec := range r.load() {
		specs = append(specs, spec)
	}
	return specs
}

// RegisterKind adds a kind to the default registry.
func RegisterKind(spec schemaruntime.Spec) error {
	return defaultRegistry.Register(spec)
}
