package runtime

import (
	"errors"
	"testing"

	schemaruntime "github.com/bluespada/ox/internal/schema/runtime"
)

func TestShouldValidateNestedValueWhenKindsAreRegistered(t *testing.T) {
	value := schemaruntime.Object(
		schemaruntime.Required("query", "search text", schemaruntime.String()),
		schemaruntime.Optional("limit", "maximum results", schemaruntime.Integer()),
		schemaruntime.Required("tags", "filters", schemaruntime.Array(schemaruntime.String())),
		schemaruntime.Optional("meta", "free-form metadata", schemaruntime.Map(schemaruntime.Any())),
	)

	if err := ValidateValue(value); err != nil {
		t.Fatalf("ValidateValue() error = %v", err)
	}
}

func TestShouldReportUnknownKindWhenKindIsNotRegistered(t *testing.T) {
	err := ValidateValue(schemaruntime.Value{Kind: "decimal"})
	if !errors.Is(err, ErrUnknownKind) {
		t.Fatalf("ValidateValue() error = %v, want ErrUnknownKind", err)
	}
}

func TestShouldReportInvalidValueWhenKindIsEmpty(t *testing.T) {
	err := ValidateValue(schemaruntime.Value{})
	if !errors.Is(err, ErrInvalidValue) {
		t.Fatalf("ValidateValue() error = %v, want ErrInvalidValue", err)
	}
}

func TestShouldRejectArrayWithoutItemsWhenValidating(t *testing.T) {
	err := ValidateValue(schemaruntime.Value{Kind: schemaruntime.KindArray})
	if !errors.Is(err, ErrInvalidValue) {
		t.Fatalf("ValidateValue() error = %v, want ErrInvalidValue", err)
	}
}

func TestShouldRejectMapWithoutValuesWhenValidating(t *testing.T) {
	err := ValidateValue(schemaruntime.Value{Kind: schemaruntime.KindMap})
	if !errors.Is(err, ErrInvalidValue) {
		t.Fatalf("ValidateValue() error = %v, want ErrInvalidValue", err)
	}
}

func TestShouldRejectNestedFieldsWhenKindIsScalar(t *testing.T) {
	items := schemaruntime.String()
	err := ValidateValue(schemaruntime.Value{Kind: schemaruntime.KindString, Items: &items})
	if !errors.Is(err, ErrInvalidValue) {
		t.Fatalf("ValidateValue() error = %v, want ErrInvalidValue", err)
	}
}

func TestShouldRejectDuplicatePropertyWhenValidating(t *testing.T) {
	value := schemaruntime.Object(
		schemaruntime.Required("name", "", schemaruntime.String()),
		schemaruntime.Optional("name", "", schemaruntime.Integer()),
	)
	err := ValidateValue(value)
	if !errors.Is(err, ErrInvalidValue) {
		t.Fatalf("ValidateValue() error = %v, want ErrInvalidValue", err)
	}
}

func TestShouldRejectEmptyPropertyNameWhenValidating(t *testing.T) {
	value := schemaruntime.Object(schemaruntime.Required("", "", schemaruntime.String()))
	err := ValidateValue(value)
	if !errors.Is(err, ErrInvalidValue) {
		t.Fatalf("ValidateValue() error = %v, want ErrInvalidValue", err)
	}
}

func TestShouldRejectInvalidPropertyValueWhenValidating(t *testing.T) {
	value := schemaruntime.Object(schemaruntime.Required("count", "", schemaruntime.Value{Kind: "decimal"}))
	err := ValidateValue(value)
	if !errors.Is(err, ErrUnknownKind) {
		t.Fatalf("ValidateValue() error = %v, want ErrUnknownKind", err)
	}
}

func TestShouldRegisterCustomKindWhenUsingCustomRegistry(t *testing.T) {
	registry := NewRegistry()
	if err := registry.Register(schemaruntime.Spec{Kind: "decimal", TypeScript: "Decimal", Scalar: true}); err != nil {
		t.Fatalf("Register() error = %v", err)
	}

	value := schemaruntime.Value{Kind: "decimal"}
	if err := registry.ValidateValue(value); err != nil {
		t.Fatalf("ValidateValue() error = %v", err)
	}
	if got := TypeScriptWith(registry, value); got != "Decimal" {
		t.Errorf("TypeScriptWith() = %q, want Decimal", got)
	}
	if err := ValidateValue(value); !errors.Is(err, ErrUnknownKind) {
		t.Fatalf("default ValidateValue() error = %v, want ErrUnknownKind", err)
	}
}

func TestShouldRejectInvalidSpecWhenRegistering(t *testing.T) {
	registry := NewRegistry()
	if err := registry.Register(schemaruntime.Spec{TypeScript: "Empty"}); !errors.Is(err, ErrInvalidSpec) {
		t.Fatalf("Register() error = %v, want ErrInvalidSpec", err)
	}
	if err := registry.Register(schemaruntime.Spec{Kind: "decimal"}); !errors.Is(err, ErrInvalidSpec) {
		t.Fatalf("Register() error = %v, want ErrInvalidSpec", err)
	}
}

func TestShouldRenderTypeScriptWhenValueIsNested(t *testing.T) {
	value := schemaruntime.Object(
		schemaruntime.Required("query", "", schemaruntime.String()),
		schemaruntime.Optional("limit", "", schemaruntime.Integer()),
		schemaruntime.Required("tags", "", schemaruntime.Array(schemaruntime.String())),
		schemaruntime.Optional("meta", "", schemaruntime.Map(schemaruntime.Any())),
		schemaruntime.Optional("when", "", schemaruntime.Date()),
		schemaruntime.Optional("blob", "", schemaruntime.Bytes()),
		schemaruntime.Optional("count", "", schemaruntime.BigInt()),
		schemaruntime.Optional("fn", "", schemaruntime.Function()),
		schemaruntime.Optional("bad key", "", schemaruntime.Boolean()),
	)

	want := "{ query: string; limit?: number; tags: Array<string>; meta?: Record<string, unknown>; when?: Date; blob?: ArrayBuffer; count?: bigint; fn?: Function; \"bad key\"?: boolean }"
	if got := TypeScript(value); got != want {
		t.Errorf("TypeScript() = %q, want %q", got, want)
	}
}

func TestShouldRenderScalarTypeScriptWhenValueIsScalar(t *testing.T) {
	cases := []struct {
		name  string
		value schemaruntime.Value
		want  string
	}{
		{name: "null", value: schemaruntime.Null(), want: "null"},
		{name: "boolean", value: schemaruntime.Boolean(), want: "boolean"},
		{name: "number", value: schemaruntime.Number(), want: "number"},
		{name: "integer", value: schemaruntime.Integer(), want: "number"},
		{name: "string", value: schemaruntime.String(), want: "string"},
		{name: "any", value: schemaruntime.Any(), want: "unknown"},
		{name: "proxy", value: schemaruntime.Proxy(), want: "unknown"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := TypeScript(tc.value); got != tc.want {
				t.Errorf("TypeScript() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestShouldRenderEnumUnionWhenEnumIsSet(t *testing.T) {
	value := schemaruntime.String()
	value.Enum = []any{"fast", "full"}

	if got := TypeScript(value); got != `"fast" | "full"` {
		t.Errorf("TypeScript() = %q, want %q", got, `"fast" | "full"`)
	}
}
