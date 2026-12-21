// Package runtime hosts the codemode tool executed by the embedded QuickJS runtime.
package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/bluespada/ox/internal/schema/transport"
)

// CodemodeName is the sole model-facing tool name.
// CodemodeCall is the codemode call signature shown in the system prompt.
// CodemodeDescription is the model-facing codemode description.
const (
	CodemodeName        = "codemode"
	CodemodeCall        = "codemode({code, status, timeoutMs?})"
	CodemodeDescription = "Execute JavaScript in an isolated QuickJS VM and return the script's completion value. Strings return verbatim, other values as JSON, and undefined or null return empty. Each call starts a new VM, so variables do not persist between calls."
)

// codemodeParameters is the JSON Schema advertised for codemode arguments.
const codemodeParameters = `{
  "type": "object",
  "properties": {
    "code": {"type": "string", "description": "JavaScript source evaluated as a global script in the QuickJS VM."},
    "status": {"type": "string", "description": "Short status describing what the code does."},
    "timeoutMs": {"type": "integer", "minimum": 0, "description": "Optional timeout in milliseconds. Omit to use the configured limit."}
  },
  "required": ["code", "status"]
}`

type codemodeArguments struct {
	Code      string `json:"code"`
	Status    string `json:"status"`
	TimeoutMs int    `json:"timeoutMs"`
}

// ErrInvalidToolArguments reports codemode arguments that are malformed or miss required fields.
var ErrInvalidToolArguments = errors.New("runtime: invalid tool arguments")

// CodemodeTool is the codemode model tool.
type CodemodeTool struct {
	options Options
	out     io.Writer
}

// NewCodemodeTool builds the codemode tool running code with options.
func NewCodemodeTool(options *Options, out io.Writer) *CodemodeTool {
	return &CodemodeTool{options: *options, out: out}
}

// Definition returns the codemode tool schema.
func (t *CodemodeTool) Definition() transport.Tool {
	return transport.Tool{
		Name:        CodemodeName,
		Description: CodemodeDescription,
		Parameters:  json.RawMessage(codemodeParameters),
	}
}

// Call prints the arguments, validates them, and evaluates the code in a fresh
// runtime bounded by the call timeout and context.
func (t *CodemodeTool) Call(ctx context.Context, arguments json.RawMessage) (string, error) {
	if t.out != nil {
		if _, err := fmt.Fprintf(t.out, "%s: %s\n", CodemodeName, arguments); err != nil {
			return "", err
		}
	}
	var args codemodeArguments
	if err := json.Unmarshal(arguments, &args); err != nil {
		return "", fmt.Errorf("%w: %w", ErrInvalidToolArguments, err)
	}
	if args.Code == "" {
		return "", fmt.Errorf("%w: code is required", ErrInvalidToolArguments)
	}
	if args.Status == "" {
		return "", fmt.Errorf("%w: status is required", ErrInvalidToolArguments)
	}
	if args.TimeoutMs < 0 {
		return "", fmt.Errorf("%w: timeoutMs must be non-negative", ErrInvalidToolArguments)
	}
	options := t.options
	options.Context = ctx
	if args.TimeoutMs > 0 {
		options.MaxExecutionTime = args.TimeoutMs
	}
	rt, err := New(&options)
	if err != nil {
		return "", err
	}
	defer rt.Close()
	return rt.Eval("codemode.js", args.Code)
}
