package runtime

import (
	"errors"
	"testing"

	"github.com/bluespada/ox/internal/protocol"
)

func TestShouldValidateNestedValueWhenKindsAreRegistered(t *testing.T) {
	value := protocol.Object(
		protocol.Required("query", "search text", protocol.String()),
		protocol.Optional("limit", "maximum results", protocol.Integer()),
		protocol.Required("tags", "filters", protocol.Array(protocol.String())),
		protocol.Optional("meta", "free-form metadata", protocol.Map(protocol.Any())),
	)

	if err := ValidateValue(&value); err != nil {
		t.Fatalf("ValidateValue() error = %v", err)
	}
}

func TestShouldReportUnknownKindWhenKindIsNotRegistered(t *testing.T) {
	err := ValidateValue(&protocol.Value{Kind: "decimal"})
	if !errors.Is(err, ErrUnknownKind) {
		t.Fatalf("ValidateValue() error = %v, want ErrUnknownKind", err)
	}
}

func TestShouldReportInvalidValueWhenKindIsEmpty(t *testing.T) {
	err := ValidateValue(&protocol.Value{})
	if !errors.Is(err, ErrInvalidValue) {
		t.Fatalf("ValidateValue() error = %v, want ErrInvalidValue", err)
	}
}

func TestShouldRejectArrayWithoutItemsWhenValidating(t *testing.T) {
	err := ValidateValue(&protocol.Value{Kind: protocol.KindArray})
	if !errors.Is(err, ErrInvalidValue) {
		t.Fatalf("ValidateValue() error = %v, want ErrInvalidValue", err)
	}
}

func TestShouldRejectMapWithoutValuesWhenValidating(t *testing.T) {
	err := ValidateValue(&protocol.Value{Kind: protocol.KindMap})
	if !errors.Is(err, ErrInvalidValue) {
		t.Fatalf("ValidateValue() error = %v, want ErrInvalidValue", err)
	}
}

func TestShouldRejectNestedFieldsWhenKindIsScalar(t *testing.T) {
	items := protocol.String()
	err := ValidateValue(&protocol.Value{Kind: protocol.KindString, Items: &items})
	if !errors.Is(err, ErrInvalidValue) {
		t.Fatalf("ValidateValue() error = %v, want ErrInvalidValue", err)
	}
}

func TestShouldRejectDuplicatePropertyWhenValidating(t *testing.T) {
	value := protocol.Object(
		protocol.Required("name", "", protocol.String()),
		protocol.Optional("name", "", protocol.Integer()),
	)
	err := ValidateValue(&value)
	if !errors.Is(err, ErrInvalidValue) {
		t.Fatalf("ValidateValue() error = %v, want ErrInvalidValue", err)
	}
}

func TestShouldRejectEmptyPropertyNameWhenValidating(t *testing.T) {
	value := protocol.Object(protocol.Required("", "", protocol.String()))
	err := ValidateValue(&value)
	if !errors.Is(err, ErrInvalidValue) {
		t.Fatalf("ValidateValue() error = %v, want ErrInvalidValue", err)
	}
}

func TestShouldRejectInvalidPropertyValueWhenValidating(t *testing.T) {
	value := protocol.Object(protocol.Required("count", "", protocol.Value{Kind: "decimal"}))
	err := ValidateValue(&value)
	if !errors.Is(err, ErrUnknownKind) {
		t.Fatalf("ValidateValue() error = %v, want ErrUnknownKind", err)
	}
}

func TestShouldRegisterCustomKindWhenUsingCustomRegistry(t *testing.T) {
	registry := NewRegistry()
	if err := registry.Register(protocol.Spec{Kind: "decimal", TypeScript: "Decimal", Scalar: true}); err != nil {
		t.Fatalf("Register() error = %v", err)
	}

	value := protocol.Value{Kind: "decimal"}
	if err := registry.ValidateValue(&value); err != nil {
		t.Fatalf("ValidateValue() error = %v", err)
	}
	if got := TypeScriptWith(registry, &value); got != "Decimal" {
		t.Errorf("TypeScriptWith() = %q, want Decimal", got)
	}
	if err := ValidateValue(&value); !errors.Is(err, ErrUnknownKind) {
		t.Fatalf("default ValidateValue() error = %v, want ErrUnknownKind", err)
	}
}

func TestShouldRejectInvalidSpecWhenRegistering(t *testing.T) {
	registry := NewRegistry()
	if err := registry.Register(protocol.Spec{TypeScript: "Empty"}); !errors.Is(err, ErrInvalidSpec) {
		t.Fatalf("Register() error = %v, want ErrInvalidSpec", err)
	}
	if err := registry.Register(protocol.Spec{Kind: "decimal"}); !errors.Is(err, ErrInvalidSpec) {
		t.Fatalf("Register() error = %v, want ErrInvalidSpec", err)
	}
}

func TestShouldRenderTypeScriptWhenValueIsNested(t *testing.T) {
	value := protocol.Object(
		protocol.Required("query", "", protocol.String()),
		protocol.Optional("limit", "", protocol.Integer()),
		protocol.Required("tags", "", protocol.Array(protocol.String())),
		protocol.Optional("meta", "", protocol.Map(protocol.Any())),
		protocol.Optional("when", "", protocol.Date()),
		protocol.Optional("blob", "", protocol.Bytes()),
		protocol.Optional("count", "", protocol.BigInt()),
		protocol.Optional("fn", "", protocol.Function()),
		protocol.Optional("bad key", "", protocol.Boolean()),
	)

	want := "{ query: string; limit?: number; tags: Array<string>; meta?: Record<string, unknown>; when?: Date; blob?: ArrayBuffer; count?: bigint; fn?: Function; \"bad key\"?: boolean }"
	if got := TypeScript(&value); got != want {
		t.Errorf("TypeScript() = %q, want %q", got, want)
	}
}

func TestShouldRenderScalarTypeScriptWhenValueIsScalar(t *testing.T) {
	cases := []struct {
		name  string
		value protocol.Value
		want  string
	}{
		{name: "null", value: protocol.Null(), want: "null"},
		{name: "boolean", value: protocol.Boolean(), want: "boolean"},
		{name: "number", value: protocol.Number(), want: "number"},
		{name: "integer", value: protocol.Integer(), want: "number"},
		{name: "string", value: protocol.String(), want: "string"},
		{name: "any", value: protocol.Any(), want: "unknown"},
		{name: "proxy", value: protocol.Proxy(), want: "unknown"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := TypeScript(&tc.value); got != tc.want {
				t.Errorf("TypeScript() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestShouldRenderEnumUnionWhenEnumIsSet(t *testing.T) {
	value := protocol.String()
	value.Enum = []any{"fast", "full"}

	if got := TypeScript(&value); got != `"fast" | "full"` {
		t.Errorf("TypeScript() = %q, want %q", got, `"fast" | "full"`)
	}
}
