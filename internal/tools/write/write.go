// Package write provides the write tool: create or overwrite a file, creating
// parent directories as needed.
package write

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/bluespada/ox/internal/protocol"
	"github.com/bluespada/ox/internal/tools"
)

// Name is the tool name exposed to the model.
const Name = "write"

type arguments struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

// WriteFunction is the write tool.
type WriteFunction struct {
	cwd string
}

// New returns the write tool for cwd.
func New(cwd string) []tools.Function {
	return []tools.Function{&WriteFunction{cwd: cwd}}
}

// Definition returns the write tool schema.
func (t *WriteFunction) Definition() tools.FunctionDefinition {
	return tools.FunctionDefinition{
		Name:        Name,
		Deferred:    true,
		Description: "Write content to a file. Creates the file if it does not exist, overwrites it if it does, and creates parent directories.",
		Parameters: []protocol.Property{
			protocol.Required("path", "Path to the file to write (relative or absolute).", protocol.String()),
			protocol.Required("content", "Content to write to the file.", protocol.String()),
		},
		Returns:      protocol.String(),
		RenderCall:   Call,
		RenderResult: Result,
		RenderMeta:   Meta,
	}
}

// Call writes content to the file.
func (t *WriteFunction) Call(ctx context.Context, raw json.RawMessage) (any, error) {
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
	path := tools.ResolvePath(t.cwd, args.Path)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", fmt.Errorf("write: %w", err)
	}
	if err := os.WriteFile(path, []byte(args.Content), 0o644); err != nil {
		return "", fmt.Errorf("write: %w", err)
	}
	return fmt.Sprintf("wrote %d bytes to %s", len(args.Content), args.Path), nil
}
