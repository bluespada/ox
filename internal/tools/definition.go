package tools

import "github.com/bluespada/ox/internal/protocol"

// FunctionDefinition is one callable function exposed to an agent inside the
// codemode VM.
//
// Name is the callable identifier: either one identifier such as "search" or a
// dotted namespace such as "fs.read". Parameters are ordered as they appear
// in declarations. Returns is the type of the resolved value; use the null
// value kind for a function with no result.
type FunctionDefinition struct {
	// Name is the callable identifier shown to the model.
	Name string `json:"name"`
	// Description explains what the tool does for the model.
	Description string `json:"description,omitempty"`
	// Parameters are the named arguments in declaration order.
	Parameters []protocol.Property `json:"parameters,omitempty"`
	// Returns is the result type.
	Returns protocol.Value `json:"returns"`
	// Examples are agent-facing usage examples.
	Examples []Example `json:"examples,omitempty"`
}

// Example is one agent-facing usage example.
type Example struct {
	// Title is a short heading for the example.
	Title string `json:"title,omitempty"`
	// Description explains when to use the example.
	Description string `json:"description,omitempty"`
	// Code is the runnable example source.
	Code string `json:"code"`
}
