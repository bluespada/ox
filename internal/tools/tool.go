// Package tools defines the contract shared by concrete tools.
//
// A Function pairs a [FunctionDefinition] with one Call implementation.
// The core runtime binds each function as a codemode opcode and the app
// renders its declaration into the system prompt. Concrete tools live in
// internal/tools/<name>, one package per tool.
package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
)

// ErrInvalidArguments reports tool arguments that do not decode or fail the
// tool's own validation.
var ErrInvalidArguments = errors.New("tools: invalid arguments")

// Function is one runnable codemode function.
type Function interface {
	// Definition describes the function name, parameters, return type, and
	// examples.
	Definition() FunctionDefinition
	// Call runs the tool with JSON object arguments keyed by parameter name.
	// The result is a string or a Go struct or map converted to a JavaScript
	// value by the opcode bridge.
	Call(ctx context.Context, arguments json.RawMessage) (any, error)
}

// DecodeArguments decodes JSON object arguments into T.
func DecodeArguments[T any](raw json.RawMessage) (T, error) {
	var args T
	if len(raw) == 0 {
		return args, nil
	}
	if err := json.Unmarshal(raw, &args); err != nil {
		return args, fmt.Errorf("%w: %w", ErrInvalidArguments, err)
	}
	return args, nil
}

// ResolvePath returns path relative to cwd unless path is already absolute.
func ResolvePath(cwd, path string) string {
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	return filepath.Join(cwd, path)
}
