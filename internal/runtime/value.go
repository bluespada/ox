package runtime

import (
	"encoding/json"
	"strings"
	"unicode"

	schemaruntime "github.com/bluespada/ox/internal/schema/runtime"
)

// maxValueDepth bounds recursive validation so a malformed tree cannot
// exhaust the stack.
const maxValueDepth = 64

// ValidateValue checks the value against the default kind registry.
func ValidateValue(value schemaruntime.Value) error {
	return defaultRegistry.ValidateValue(value)
}

// ValidateValue checks the value against a specific kind registry.
func (r *Registry) ValidateValue(value schemaruntime.Value) error {
	return r.validateValue(value, 0)
}

func (r *Registry) validateValue(value schemaruntime.Value, depth int) error {
	if depth > maxValueDepth {
		return newError(ErrInvalidValue, msgDepthExceeded, maxValueDepth)
	}
	if value.Kind == "" {
		return newError(ErrInvalidValue, msgKindRequired)
	}
	spec, ok := r.Lookup(value.Kind)
	if !ok {
		return newError(ErrUnknownKind, msgUnknownKind, value.Kind)
	}
	if spec.Scalar {
		if value.Items != nil {
			return newError(ErrInvalidValue, msgUnexpectedItems, value.Kind)
		}
		if len(value.Properties) > 0 {
			return newError(ErrInvalidValue, msgUnexpectedProps, value.Kind)
		}
		if value.Values != nil {
			return newError(ErrInvalidValue, msgUnexpectedValues, value.Kind)
		}
		return nil
	}
	switch value.Kind {
	case schemaruntime.KindArray:
		if value.Items == nil {
			return newError(ErrInvalidValue, msgItemsRequired)
		}
		if len(value.Properties) > 0 {
			return newError(ErrInvalidValue, msgUnexpectedProps, value.Kind)
		}
		if value.Values != nil {
			return newError(ErrInvalidValue, msgUnexpectedValues, value.Kind)
		}
		return r.validateValue(*value.Items, depth+1)
	case schemaruntime.KindObject:
		if value.Items != nil {
			return newError(ErrInvalidValue, msgUnexpectedItems, value.Kind)
		}
		if value.Values != nil {
			return newError(ErrInvalidValue, msgUnexpectedValues, value.Kind)
		}
		seen := make(map[string]struct{}, len(value.Properties))
		for _, property := range value.Properties {
			if property.Name == "" {
				return newError(ErrInvalidValue, msgPropertyName)
			}
			if _, exists := seen[property.Name]; exists {
				return newError(ErrInvalidValue, msgDuplicateProperty, property.Name)
			}
			seen[property.Name] = struct{}{}
			if err := r.validateValue(property.Value, depth+1); err != nil {
				return newError(ErrInvalidValue, msgPropertyValue, property.Name, err)
			}
		}
		return nil
	case schemaruntime.KindMap:
		if value.Values == nil {
			return newError(ErrInvalidValue, msgValuesRequired)
		}
		if value.Items != nil {
			return newError(ErrInvalidValue, msgUnexpectedItems, value.Kind)
		}
		if len(value.Properties) > 0 {
			return newError(ErrInvalidValue, msgUnexpectedProps, value.Kind)
		}
		return r.validateValue(*value.Values, depth+1)
	default:
		// A custom non-scalar kind defines its own nested semantics.
		return nil
	}
}

// TypeScript renders the value as a TypeScript type using the default kind
// registry. Unknown kinds render as unknown.
func TypeScript(value schemaruntime.Value) string {
	return TypeScriptWith(defaultRegistry, value)
}

// TypeScriptWith renders the value as a TypeScript type using a specific kind
// registry.
func TypeScriptWith(registry *Registry, value schemaruntime.Value) string {
	if len(value.Enum) > 0 {
		parts := make([]string, 0, len(value.Enum))
		for _, item := range value.Enum {
			encoded, err := json.Marshal(item)
			if err != nil {
				continue
			}
			parts = append(parts, string(encoded))
		}
		if len(parts) > 0 {
			return strings.Join(parts, " | ")
		}
	}
	switch value.Kind {
	case schemaruntime.KindArray:
		item := "unknown"
		if value.Items != nil {
			item = TypeScriptWith(registry, *value.Items)
		}
		return "Array<" + item + ">"
	case schemaruntime.KindObject:
		if len(value.Properties) == 0 {
			return "{}"
		}
		parts := make([]string, 0, len(value.Properties))
		for _, property := range value.Properties {
			name := property.Name
			if !isIdentifier(name) {
				encoded, err := json.Marshal(name)
				if err == nil {
					name = string(encoded)
				}
			}
			optional := ""
			if !property.Required {
				optional = "?"
			}
			parts = append(parts, name+optional+": "+TypeScriptWith(registry, property.Value))
		}
		return "{ " + strings.Join(parts, "; ") + " }"
	case schemaruntime.KindMap:
		values := "unknown"
		if value.Values != nil {
			values = TypeScriptWith(registry, *value.Values)
		}
		return "Record<string, " + values + ">"
	}
	if spec, ok := registry.Lookup(value.Kind); ok {
		return spec.TypeScript
	}
	return "unknown"
}

// isIdentifier reports whether name is a valid JavaScript identifier.
func isIdentifier(name string) bool {
	if name == "" {
		return false
	}
	for index, r := range name {
		if index == 0 {
			if r != '_' && r != '$' && !unicode.IsLetter(r) {
				return false
			}
			continue
		}
		if r != '_' && r != '$' && !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			return false
		}
	}
	return true
}
