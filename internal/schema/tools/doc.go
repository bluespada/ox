// Package tools defines the struct types for callable tools exposed to
// agents.
//
// This package contains data definitions only. Behaviour lives in
// internal/core/runtime: tool validation, declaration rendering, opcode
// registration, and argument conversion.
//
// A [Tool] is a named function with typed parameters and a typed return value.
// Its types are internal/schema/runtime Values, so every type a tool declares
// is also a type the QuickJS bridge can convert between Go and the codemode VM.
//
// A tool definition is the single source for:
//
//   - the model-facing tool definition (name, description, parameters);
//   - the agent-facing declaration rendered in internal/core/runtime;
//   - runtime argument validation and opcode registration in
//     internal/core/runtime.
//
// Concrete tools live in internal/tools/<name>, one package per tool. Each
// concrete tool returns a [Tool] definition and executes one call; the core
// runtime registers the opcode and converts arguments.
package tools
