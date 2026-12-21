package runtime

import (
	"sync"

	schemaruntime "github.com/bluespada/ox/internal/schema/runtime"
)

// Registry maps schema kinds to their Specs. A Registry is safe for concurrent
// use. Registering a new kind is how future QuickJS conversions are added.
type Registry struct {
	mu    sync.RWMutex
	specs map[schemaruntime.Kind]schemaruntime.Spec
}

// NewRegistry returns an empty Registry.
func NewRegistry() *Registry {
	return &Registry{specs: map[schemaruntime.Kind]schemaruntime.Spec{}}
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

// Register adds or replaces the spec for spec.Kind.
func (r *Registry) Register(spec schemaruntime.Spec) error {
	if spec.Kind == "" {
		return newError(ErrInvalidSpec, msgSpecKindRequired)
	}
	if spec.TypeScript == "" {
		return newError(ErrInvalidSpec, msgSpecTypeScript, spec.Kind)
	}
	r.mu.Lock()
	if r.specs == nil {
		r.specs = map[schemaruntime.Kind]schemaruntime.Spec{}
	}
	r.specs[spec.Kind] = spec
	r.mu.Unlock()
	return nil
}

// Lookup returns the spec registered for kind.
func (r *Registry) Lookup(kind schemaruntime.Kind) (schemaruntime.Spec, bool) {
	r.mu.RLock()
	spec, ok := r.specs[kind]
	r.mu.RUnlock()
	return spec, ok
}

// Kinds returns every registered spec. Map iteration order is unspecified;
// callers that need stable output should sort the result.
func (r *Registry) Kinds() []schemaruntime.Spec {
	r.mu.RLock()
	specs := make([]schemaruntime.Spec, 0, len(r.specs))
	for _, spec := range r.specs {
		specs = append(specs, spec)
	}
	r.mu.RUnlock()
	return specs
}

// RegisterKind adds a kind to the default registry.
func RegisterKind(spec schemaruntime.Spec) error {
	return defaultRegistry.Register(spec)
}
