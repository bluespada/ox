// Package read provides the read tool: read a text file, optionally paged by
// line offset and limit.
package read

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/bluespada/ox/internal/protocol"
	"github.com/bluespada/ox/internal/tools"
)

// Name is the tool name exposed to the model.
const Name = "read"

type arguments struct {
	Path   string `json:"path"`
	Offset int    `json:"offset"`
	Limit  int    `json:"limit"`
}

// ReadFunction is the read tool.
type ReadFunction struct {
	cwd string
}

// New returns the read tool for cwd.
func New(cwd string) []tools.Function {
	return []tools.Function{&ReadFunction{cwd: cwd}}
}

// Definition returns the read tool schema.
func (t *ReadFunction) Definition() tools.FunctionDefinition {
	return tools.FunctionDefinition{
		Name:        Name,
		Deferred:    true,
		Description: "Read a text file and return its lines. Use offset and limit to page through large files.",
		Parameters: []protocol.Property{
			protocol.Required("path", "Path to the file to read (relative or absolute).", protocol.String()),
			protocol.Optional("offset", "Line number to start reading from (1-indexed).", protocol.Integer()),
			protocol.Optional("limit", "Maximum number of lines to read.", protocol.Integer()),
		},
		Returns:      protocol.String(),
		RenderCall:   Call,
		RenderResult: Result,
		RenderMeta:   Meta,
	}
}

// Call reads the file and returns the selected lines joined by newlines.
func (t *ReadFunction) Call(ctx context.Context, raw json.RawMessage) (any, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	args, err := tools.DecodeArguments[arguments](raw)
	if err != nil {
		return "", err
	}
	if args.Path == "" {
		return "", fmt.Errorf("%w: path is required", tools.ErrInvalidArguments)
	}
	if args.Offset < 0 {
		return "", fmt.Errorf("%w: offset must be non-negative", tools.ErrInvalidArguments)
	}
	if args.Limit < 0 {
		return "", fmt.Errorf("%w: limit must be non-negative", tools.ErrInvalidArguments)
	}
	data, err := os.ReadFile(tools.ResolvePath(t.cwd, args.Path))
	if err != nil {
		return "", fmt.Errorf("read: %w", err)
	}
	lines := strings.Split(string(data), "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	start := args.Offset - 1
	if start < 0 {
		start = 0
	}
	if start >= len(lines) {
		return "", nil
	}
	end := len(lines)
	if args.Limit > 0 && start+args.Limit < end {
		end = start + args.Limit
	}
	return strings.Join(lines[start:end], "\n"), nil
}
