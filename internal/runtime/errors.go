package runtime

import (
	"errors"
	"fmt"
)

// Errors reported by schema validation and kind registration.
var (
	ErrUnknownKind      = errors.New("runtime schema: unknown kind")
	ErrInvalidValue     = errors.New("runtime schema: invalid value")
	ErrInvalidSpec      = errors.New("runtime schema: invalid kind spec")
	ErrInvalidTool      = errors.New("tools schema: invalid tool")
	ErrInvalidParameter = errors.New("tools schema: invalid parameter")
)

const (
	msgKindRequired        = "kind is required"
	msgUnknownKind         = "unknown kind %q"
	msgSpecKindRequired    = "kind is required"
	msgSpecTypeScript      = "kind %q requires a TypeScript name"
	msgDepthExceeded       = "value nesting exceeds %d levels"
	msgUnexpectedItems     = "%s cannot have items"
	msgUnexpectedProps     = "%s cannot have properties"
	msgUnexpectedValues    = "%s cannot have values"
	msgItemsRequired       = "array requires items"
	msgValuesRequired      = "map requires values"
	msgPropertyName        = "property name is required"
	msgDuplicateProperty   = "duplicate property %q"
	msgPropertyValue       = "property %q: %w"
	msgNameRequired        = "name is required"
	msgNameSegment         = "name %q has an invalid identifier %q"
	msgParameterName       = "parameter name is required"
	msgParameterSegment    = "parameter %q is not a valid identifier"
	msgDuplicateParam      = "duplicate parameter %q"
	msgParameterValue      = "parameter %q: %w"
	msgReturnValue         = "return value: %w"
	msgExampleCode         = "example %d requires code"
	msgOpcodeDot           = "opcode %q cannot contain a dot"
	msgReturnNotInFunction = "return not in a function"
)

// newError wraps a sentinel error with a message constant and arguments.
func newError(sentinel error, format string, args ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{sentinel}, args...)...)
}
