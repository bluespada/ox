// Package runtime defines the struct types for values that cross the QuickJS
// boundary between Go and the codemode VM.
//
// This package contains data definitions only. Behaviour lives in
// internal/core/runtime: the kind registry, validation, TypeScript rendering,
// and conversion between Go and QuickJS.
//
// A [Value] is a small JSON-serializable type tree: a [Kind] plus the nested
// shapes that kind needs (array items, object properties, map values). It is
// the single description of a value used by:
//
//   - tool parameters and return types in internal/schema/tools;
//   - TypeScript-like declarations and code examples rendered for agents;
//   - argument validation and conversion in internal/core/runtime.
//
// # Kinds
//
// Kinds are open strings rather than a closed enum. Every kind is described by
// a [Spec] held in a registry in internal/core/runtime. The default registry
// holds the kinds the bundled QuickJS bridge converts today:
//
//	null      JavaScript null
//	boolean   JavaScript boolean
//	number    JavaScript number (float64)
//	integer   JavaScript number restricted to integers up to ±2^53
//	string    JavaScript string
//	array     JavaScript Array; Items is the element Value
//	object    JavaScript object with fixed properties; Properties lists them
//	map       JavaScript object with arbitrary string keys; Values is the value type
//	any       any JavaScript value
//	date      JavaScript Date, time.Time on the Go side
//	bytes     ArrayBuffer or typed array, []byte on the Go side
//	bigint    JavaScript BigInt, *big.Int on the Go side
//	function  JavaScript function, Go func on the Go side
//
// New QuickJS conversions are added by registering a [Spec] in
// internal/core/runtime; existing consumers need no change because they read
// the registry instead of switching over a closed set.
//
// # Conversion notes
//
// The Go types behind these kinds are the ones qjs converts in both directions:
//
//   - nil maps, slices, and pointers become JavaScript null; non-nil empty
//     values become [] and {}.
//   - JavaScript undefined and null both decode to Go nil or zero values, so
//     an omitted optional value is indistinguishable from null. Optional
//     presence is expressed by the property's Required flag, not by the value
//     kind.
//   - JavaScript numbers are float64. Integers stay exact only within
//     ±2^53; larger values need the bigint kind.
//   - json.RawMessage is not a qjs kind: a named []byte converts as a slice
//     of byte numbers, not as embedded JSON.
//   - ProxyValue wrappers from qjs.Context.NewProxyValue are opaque
//     pass-through handles, not a schema kind.
package runtime
