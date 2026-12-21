package runtime

import (
	"errors"
	"testing"

	schemaruntime "github.com/bluespada/ox/internal/schema/runtime"
	schematools "github.com/bluespada/ox/internal/schema/tools"
)

func validSchemaTool() schematools.Tool {
	return schematools.Tool{
		Name:        "search",
		Description: "Search the workspace.",
		Parameters: []schemaruntime.Property{
			schemaruntime.Required("query", "search text", schemaruntime.String()),
			schemaruntime.Optional("limit", "maximum results", schemaruntime.Integer()),
		},
		Returns: schemaruntime.Array(schemaruntime.String()),
		Examples: []schematools.Example{
			{Title: "basic", Code: `search({query: "sessions"})`},
		},
	}
}

func TestShouldValidateToolWhenNameParametersAndReturnAreValid(t *testing.T) {
	if err := ValidateTool(validSchemaTool()); err != nil {
		t.Fatalf("ValidateTool() error = %v", err)
	}
}

func TestShouldValidateDottedToolNameWhenNameHasNamespace(t *testing.T) {
	tool := validSchemaTool()
	tool.Name = "fs.read"

	if err := ValidateTool(tool); err != nil {
		t.Fatalf("ValidateTool() error = %v", err)
	}
}

func TestShouldRejectToolWhenNameIsInvalid(t *testing.T) {
	cases := []string{"", "1search", "bad name", "ns..name", "ns."}
	for _, name := range cases {
		t.Run(name, func(t *testing.T) {
			tool := validSchemaTool()
			tool.Name = name

			err := ValidateTool(tool)
			if !errors.Is(err, ErrInvalidTool) {
				t.Fatalf("ValidateTool() error = %v, want ErrInvalidTool", err)
			}
		})
	}
}

func TestShouldRejectParameterWhenNameIsDuplicate(t *testing.T) {
	tool := validSchemaTool()
	tool.Parameters = append(tool.Parameters, schemaruntime.Required("query", "", schemaruntime.String()))

	err := ValidateTool(tool)
	if !errors.Is(err, ErrInvalidParameter) {
		t.Fatalf("ValidateTool() error = %v, want ErrInvalidParameter", err)
	}
}

func TestShouldRejectParameterWhenNameIsInvalid(t *testing.T) {
	tool := validSchemaTool()
	tool.Parameters = []schemaruntime.Property{schemaruntime.Required("bad-name", "", schemaruntime.String())}

	err := ValidateTool(tool)
	if !errors.Is(err, ErrInvalidParameter) {
		t.Fatalf("ValidateTool() error = %v, want ErrInvalidParameter", err)
	}
}

func TestShouldRejectParameterWhenValueKindIsUnknown(t *testing.T) {
	tool := validSchemaTool()
	tool.Parameters = []schemaruntime.Property{schemaruntime.Required("count", "", schemaruntime.Value{Kind: "decimal"})}

	err := ValidateTool(tool)
	if !errors.Is(err, ErrUnknownKind) {
		t.Fatalf("ValidateTool() error = %v, want ErrUnknownKind", err)
	}
}

func TestShouldRejectToolWhenReturnKindIsUnknown(t *testing.T) {
	tool := validSchemaTool()
	tool.Returns = schemaruntime.Value{Kind: "decimal"}

	err := ValidateTool(tool)
	if !errors.Is(err, ErrUnknownKind) {
		t.Fatalf("ValidateTool() error = %v, want ErrUnknownKind", err)
	}
}

func TestShouldRejectExampleWhenCodeIsEmpty(t *testing.T) {
	tool := validSchemaTool()
	tool.Examples = []schematools.Example{{Title: "empty"}}

	err := ValidateTool(tool)
	if !errors.Is(err, ErrInvalidTool) {
		t.Fatalf("ValidateTool() error = %v, want ErrInvalidTool", err)
	}
}

func TestShouldRenderSignatureWhenParametersAreMixedRequired(t *testing.T) {
	want := "search(query: string, limit?: number): Promise<Array<string>>"
	if got := ToolSignature(validSchemaTool()); got != want {
		t.Errorf("ToolSignature() = %q, want %q", got, want)
	}
}

func TestShouldRenderDeclarationWhenDescriptionIsSingleLine(t *testing.T) {
	want := "/** Search the workspace. */\nsearch(query: string, limit?: number): Promise<Array<string>>"
	if got := ToolDeclaration(validSchemaTool()); got != want {
		t.Errorf("ToolDeclaration() = %q, want %q", got, want)
	}
}

func TestShouldRenderDeclarationWhenDescriptionIsMultiline(t *testing.T) {
	tool := validSchemaTool()
	tool.Description = "Search the workspace.\nReturns matching paths."

	want := "/**\n * Search the workspace.\n * Returns matching paths.\n */\nsearch(query: string, limit?: number): Promise<Array<string>>"
	if got := ToolDeclaration(tool); got != want {
		t.Errorf("ToolDeclaration() = %q, want %q", got, want)
	}
}

func TestShouldRenderSignatureAloneWhenDescriptionIsEmpty(t *testing.T) {
	tool := validSchemaTool()
	tool.Description = ""

	want := "search(query: string, limit?: number): Promise<Array<string>>"
	if got := ToolDeclaration(tool); got != want {
		t.Errorf("ToolDeclaration() = %q, want %q", got, want)
	}
}
