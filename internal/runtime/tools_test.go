package runtime

import (
	"errors"
	"testing"

	"github.com/bluespada/ox/internal/protocol"
	"github.com/bluespada/ox/internal/tools"
)

func validSchemaTool() tools.FunctionDefinition {
	return tools.FunctionDefinition{
		Name:        "search",
		Description: "Search the workspace.",
		Parameters: []protocol.Property{
			protocol.Required("query", "search text", protocol.String()),
			protocol.Optional("limit", "maximum results", protocol.Integer()),
		},
		Returns: protocol.Array(protocol.String()),
		Examples: []tools.Example{
			{Title: "basic", Code: `search({query: "sessions"})`},
		},
	}
}

func TestShouldValidateToolWhenNameParametersAndReturnAreValid(t *testing.T) {
	if err := ValidateFunction(ptr(validSchemaTool())); err != nil {
		t.Fatalf("ValidateTool() error = %v", err)
	}
}

func TestShouldValidateDottedToolNameWhenNameHasNamespace(t *testing.T) {
	tool := validSchemaTool()
	tool.Name = "fs.read"

	if err := ValidateFunction(&tool); err != nil {
		t.Fatalf("ValidateTool() error = %v", err)
	}
}

func TestShouldRejectToolWhenNameIsInvalid(t *testing.T) {
	cases := []string{"", "1search", "bad name", "ns..name", "ns."}
	for _, name := range cases {
		t.Run(name, func(t *testing.T) {
			tool := validSchemaTool()
			tool.Name = name

			err := ValidateFunction(&tool)
			if !errors.Is(err, ErrInvalidTool) {
				t.Fatalf("ValidateTool() error = %v, want ErrInvalidTool", err)
			}
		})
	}
}

func TestShouldRejectParameterWhenNameIsDuplicate(t *testing.T) {
	tool := validSchemaTool()
	tool.Parameters = append(tool.Parameters, protocol.Required("query", "", protocol.String()))

	err := ValidateFunction(&tool)
	if !errors.Is(err, ErrInvalidParameter) {
		t.Fatalf("ValidateTool() error = %v, want ErrInvalidParameter", err)
	}
}

func TestShouldRejectParameterWhenNameIsInvalid(t *testing.T) {
	tool := validSchemaTool()
	tool.Parameters = []protocol.Property{protocol.Required("bad-name", "", protocol.String())}

	err := ValidateFunction(&tool)
	if !errors.Is(err, ErrInvalidParameter) {
		t.Fatalf("ValidateTool() error = %v, want ErrInvalidParameter", err)
	}
}

func TestShouldRejectParameterWhenValueKindIsUnknown(t *testing.T) {
	tool := validSchemaTool()
	tool.Parameters = []protocol.Property{protocol.Required("count", "", protocol.Value{Kind: "decimal"})}

	err := ValidateFunction(&tool)
	if !errors.Is(err, ErrUnknownKind) {
		t.Fatalf("ValidateTool() error = %v, want ErrUnknownKind", err)
	}
}

func TestShouldRejectToolWhenReturnKindIsUnknown(t *testing.T) {
	tool := validSchemaTool()
	tool.Returns = protocol.Value{Kind: "decimal"}

	err := ValidateFunction(&tool)
	if !errors.Is(err, ErrUnknownKind) {
		t.Fatalf("ValidateTool() error = %v, want ErrUnknownKind", err)
	}
}

func TestShouldRejectExampleWhenCodeIsEmpty(t *testing.T) {
	tool := validSchemaTool()
	tool.Examples = []tools.Example{{Title: "empty"}}

	err := ValidateFunction(&tool)
	if !errors.Is(err, ErrInvalidTool) {
		t.Fatalf("ValidateTool() error = %v, want ErrInvalidTool", err)
	}
}

func TestShouldRenderSignatureWhenParametersAreMixedRequired(t *testing.T) {
	want := "search(query: string, limit?: number): Promise<Array<string>>"
	if got := FunctionSignature(ptr(validSchemaTool())); got != want {
		t.Errorf("ToolSignature() = %q, want %q", got, want)
	}
}

func TestShouldRenderDeclarationWhenDescriptionIsSingleLine(t *testing.T) {
	want := "/** Search the workspace. */\nsearch(query: string, limit?: number): Promise<Array<string>>"
	if got := FunctionDeclaration(ptr(validSchemaTool())); got != want {
		t.Errorf("ToolDeclaration() = %q, want %q", got, want)
	}
}

func TestShouldRenderDeclarationWhenDescriptionIsMultiline(t *testing.T) {
	tool := validSchemaTool()
	tool.Description = "Search the workspace.\nReturns matching paths."

	want := "/**\n * Search the workspace.\n * Returns matching paths.\n */\nsearch(query: string, limit?: number): Promise<Array<string>>"
	if got := FunctionDeclaration(&tool); got != want {
		t.Errorf("ToolDeclaration() = %q, want %q", got, want)
	}
}

func TestShouldRenderSignatureAloneWhenDescriptionIsEmpty(t *testing.T) {
	tool := validSchemaTool()
	tool.Description = ""

	want := "search(query: string, limit?: number): Promise<Array<string>>"
	if got := FunctionDeclaration(&tool); got != want {
		t.Errorf("ToolDeclaration() = %q, want %q", got, want)
	}
}
func ptr[T any](value T) *T { return &value }
