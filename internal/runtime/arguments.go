package runtime

import (
	"encoding/json"
	"fmt"
	"math"

	"github.com/bluespada/ox/internal/protocol"
	"github.com/bluespada/ox/internal/tools"
)

// ValidateArguments checks a decoded argument map against the tool's parameter
// schema and returns it with defaults filled in. Unknown keys, missing
// required parameters, and values whose kind or enum does not match fail with
// tools.ErrInvalidArguments.
func ValidateArguments(definition *tools.FunctionDefinition, values map[string]any) (map[string]any, error) {
	if definition == nil {
		return values, nil
	}
	byName := make(map[string]*protocol.Property, len(definition.Parameters))
	valid := make(map[string]any, len(definition.Parameters))
	for i := range definition.Parameters {
		parameter := &definition.Parameters[i]
		byName[parameter.Name] = parameter
	}
	for key, value := range values {
		parameter, ok := byName[key]
		if !ok {
			return nil, fmt.Errorf("%w: unknown argument %s", tools.ErrInvalidArguments, key)
		}
		if err := validateArgument(value, &parameter.Value); err != nil {
			return nil, fmt.Errorf("%w: %s: %v", tools.ErrInvalidArguments, key, err)
		}
		valid[key] = value
	}
	for i := range definition.Parameters {
		parameter := &definition.Parameters[i]
		if _, present := valid[parameter.Name]; present {
			continue
		}
		if parameter.Required {
			return nil, fmt.Errorf("%w: %s is required", tools.ErrInvalidArguments, parameter.Name)
		}
		if parameter.Value.Default != nil {
			valid[parameter.Name] = parameter.Value.Default
		}
	}
	return valid, nil
}

// validateArgument checks one decoded value against its declared value kind.
// A nil value is accepted: JavaScript null and undefined both arrive as nil,
// and presence is decided by the required check in ValidateArguments.
func validateArgument(value any, schema *protocol.Value) error {
	if value == nil {
		return nil
	}
	if len(schema.Enum) > 0 && !matchesEnum(value, schema.Enum) {
		return fmt.Errorf("value %v is not one of the allowed values", value)
	}
	switch schema.Kind {
	case protocol.KindAny, "":
		return nil
	case protocol.KindString:
		if _, ok := value.(string); !ok {
			return fmt.Errorf("want string, got %T", value)
		}
	case protocol.KindBoolean:
		if _, ok := value.(bool); !ok {
			return fmt.Errorf("want boolean, got %T", value)
		}
	case protocol.KindNumber:
		if _, ok := numberValue(value); !ok {
			return fmt.Errorf("want number, got %T", value)
		}
	case protocol.KindInteger:
		number, ok := numberValue(value)
		if !ok || math.Trunc(number) != number {
			return fmt.Errorf("want integer, got %v", value)
		}
	case protocol.KindArray:
		items, ok := value.([]any)
		if !ok {
			return fmt.Errorf("want array, got %T", value)
		}
		if schema.Items == nil {
			return nil
		}
		for _, item := range items {
			if err := validateArgument(item, schema.Items); err != nil {
				return err
			}
		}
	case protocol.KindObject:
		object, ok := value.(map[string]any)
		if !ok {
			return fmt.Errorf("want object, got %T", value)
		}
		byName := make(map[string]*protocol.Property, len(schema.Properties))
		for i := range schema.Properties {
			byName[schema.Properties[i].Name] = &schema.Properties[i]
		}
		for key, member := range object {
			property, ok := byName[key]
			if !ok {
				return fmt.Errorf("unknown property %s", key)
			}
			if err := validateArgument(member, &property.Value); err != nil {
				return fmt.Errorf("%s: %w", key, err)
			}
		}
	case protocol.KindMap:
		object, ok := value.(map[string]any)
		if !ok {
			return fmt.Errorf("want object, got %T", value)
		}
		if schema.Values == nil {
			return nil
		}
		for key, member := range object {
			if err := validateArgument(member, schema.Values); err != nil {
				return fmt.Errorf("%s: %w", key, err)
			}
		}
	}
	return nil
}

// numberValue reports the float64 a decoded JSON number carries. json.Unmarshal
// decodes every number to float64, so the other cases only matter for callers
// that build argument maps in Go.
func numberValue(value any) (float64, bool) {
	switch number := value.(type) {
	case float64:
		return number, true
	case float32:
		return float64(number), true
	case int:
		return float64(number), true
	case int64:
		return float64(number), true
	case json.Number:
		parsed, err := number.Float64()
		return parsed, err == nil
	default:
		return 0, false
	}
}

func matchesEnum(value any, enum []any) bool {
	for _, allowed := range enum {
		if fmt.Sprint(allowed) == fmt.Sprint(value) {
			return true
		}
	}
	return false
}
