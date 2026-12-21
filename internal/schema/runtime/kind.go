package runtime

// Kind names one JavaScript value category. Kind values are open: register a
// Spec for a new Kind in internal/core/runtime to make it usable in a Value.
type Kind string

// Kinds converted by the bundled QuickJS bridge.
const (
	KindNull     Kind = "null"
	KindBoolean  Kind = "boolean"
	KindNumber   Kind = "number"
	KindInteger  Kind = "integer"
	KindString   Kind = "string"
	KindArray    Kind = "array"
	KindObject   Kind = "object"
	KindMap      Kind = "map"
	KindAny      Kind = "any"
	KindDate     Kind = "date"
	KindBytes    Kind = "bytes"
	KindBigInt   Kind = "bigint"
	KindFunction Kind = "function"
	KindProxy    Kind = "proxy"
)

// Spec describes one Kind for validation and declaration rendering.
type Spec struct {
	// Kind is the unique kind name.
	Kind Kind
	// TypeScript is the type name rendered in agent declarations.
	TypeScript string
	// Scalar reports that the kind has no nested schema fields. Array, object
	// and map are the only kinds that carry nested values.
	Scalar bool
}
