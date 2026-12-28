package runtime

import (
	"strings"

	"github.com/bluespada/ox/internal/tools"
)

// ValidateFunction checks the function name, parameters, return type, and
// examples.
func ValidateFunction(tool *tools.FunctionDefinition) error {
	if tool.Name == "" {
		return newError(ErrInvalidTool, msgNameRequired)
	}
	for _, segment := range strings.Split(tool.Name, ".") {
		if !isIdentifier(segment) {
			return newError(ErrInvalidTool, msgNameSegment, tool.Name, segment)
		}
	}
	seen := make(map[string]struct{}, len(tool.Parameters))
	for i := range tool.Parameters {
		parameter := &tool.Parameters[i]
		if parameter.Name == "" {
			return newError(ErrInvalidParameter, msgParameterName)
		}
		if !isIdentifier(parameter.Name) {
			return newError(ErrInvalidParameter, msgParameterSegment, parameter.Name)
		}
		if _, exists := seen[parameter.Name]; exists {
			return newError(ErrInvalidParameter, msgDuplicateParam, parameter.Name)
		}
		seen[parameter.Name] = struct{}{}
		if err := ValidateValue(&parameter.Value); err != nil {
			return newError(ErrInvalidParameter, msgParameterValue, parameter.Name, err)
		}
	}
	if err := ValidateValue(&tool.Returns); err != nil {
		return newError(ErrInvalidTool, msgReturnValue, err)
	}
	for index, example := range tool.Examples {
		if example.Code == "" {
			return newError(ErrInvalidTool, msgExampleCode, index)
		}
	}
	return nil
}

// FunctionSignature renders the function as a TypeScript-like call signature
// with an async return type, for example
// "search(query: string, limit?: number): Promise<Array<string>>".
func FunctionSignature(tool *tools.FunctionDefinition) string {
	parameters := make([]string, 0, len(tool.Parameters))
	for i := range tool.Parameters {
		parameter := &tool.Parameters[i]
		optional := ""
		if !parameter.Required {
			optional = "?"
		}
		parameters = append(parameters, parameter.Name+optional+": "+TypeScript(&parameter.Value))
	}
	return tool.Name + "(" + strings.Join(parameters, ", ") + "): Promise<" + TypeScript(&tool.Returns) + ">"
}

// FunctionDeclaration renders the description as a doc comment followed by
// the call signature. It returns the signature alone when the function has no
// description.
func FunctionDeclaration(tool *tools.FunctionDefinition) string {
	signature := FunctionSignature(tool)
	if tool.Description == "" {
		return signature
	}
	if !strings.Contains(tool.Description, "\n") {
		return "/** " + tool.Description + " */\n" + signature
	}
	var builder strings.Builder
	builder.WriteString("/**\n")
	for _, line := range strings.Split(tool.Description, "\n") {
		builder.WriteString(" * ")
		builder.WriteString(line)
		builder.WriteString("\n")
	}
	builder.WriteString(" */\n")
	builder.WriteString(signature)
	return builder.String()
}
