// Package edit provides the edit and edit_patch tools.
//
// The edit tool replaces one exact, unique text match in a file. The
// edit_patch tool applies a unified diff without third-party dependencies.
package edit

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	schemaruntime "github.com/bluespada/ox/internal/schema/runtime"
	schematools "github.com/bluespada/ox/internal/schema/tools"
	"github.com/bluespada/ox/internal/tools"
)

// Tool names exposed to the model.
const (
	Name      = "edit"
	PatchName = "edit_patch"
)

type replaceArguments struct {
	Path    string `json:"path"`
	OldText string `json:"oldText"`
	NewText string `json:"newText"`
}

type patchArguments struct {
	Path  string `json:"path"`
	Patch string `json:"patch"`
}

// Tool is the simple string-replace edit tool.
type Tool struct {
	cwd string
}

// PatchTool is the unified-diff edit tool.
type PatchTool struct {
	cwd string
}

// New returns the edit and edit_patch tools for cwd.
func New(cwd string) []tools.Tool {
	return []tools.Tool{&Tool{cwd: cwd}, &PatchTool{cwd: cwd}}
}

// Definition returns the edit tool schema.
func (t *Tool) Definition() schematools.Tool {
	return schematools.Tool{
		Name:        Name,
		Description: "Edit a file by replacing one exact text match with new text. The old text must occur exactly once in the file. Use edit_patch for unified diffs or write for full rewrites.",
		Parameters: []schemaruntime.Property{
			schemaruntime.Required("path", "Path to the file to edit (relative or absolute).", schemaruntime.String()),
			schemaruntime.Required("oldText", "Exact text to replace. It must occur exactly once in the file.", schemaruntime.String()),
			schemaruntime.Required("newText", "Replacement text.", schemaruntime.String()),
		},
		Returns: schemaruntime.String(),
	}
}

// Definition returns the edit_patch tool schema.
func (t *PatchTool) Definition() schematools.Tool {
	return schematools.Tool{
		Name:        PatchName,
		Description: "Apply a unified diff patch to a file. The patch may include ---/+++ file headers and one or more @@ hunks; context, removal, and addition lines are matched against the file.",
		Parameters: []schemaruntime.Property{
			schemaruntime.Required("path", "Path to the file to patch (relative or absolute).", schemaruntime.String()),
			schemaruntime.Required("patch", "Unified diff text with @@ -start,count +start,count @@ hunk headers.", schemaruntime.String()),
		},
		Returns: schemaruntime.String(),
	}
}

// Call replaces oldText with newText in the file.
func (t *Tool) Call(ctx context.Context, raw json.RawMessage) (any, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	args, err := tools.DecodeArguments[replaceArguments](raw)
	if err != nil {
		return "", err
	}
	if args.Path == "" {
		return "", fmt.Errorf("%w: path is required", tools.ErrInvalidArguments)
	}
	if args.OldText == "" {
		return "", fmt.Errorf("%w: oldText is required", tools.ErrInvalidArguments)
	}
	path := tools.ResolvePath(t.cwd, args.Path)
	info, err := os.Stat(path)
	if err != nil {
		return "", fmt.Errorf("edit: %w", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("edit: %w", err)
	}
	content := string(data)
	count := strings.Count(content, args.OldText)
	if count == 0 {
		return "", fmt.Errorf("edit: oldText not found in %s", args.Path)
	}
	if count > 1 {
		return "", fmt.Errorf("edit: oldText occurs %d times in %s; include more context so it matches once", count, args.Path)
	}
	updated := strings.Replace(content, args.OldText, args.NewText, 1)
	if err := os.WriteFile(path, []byte(updated), info.Mode().Perm()); err != nil {
		return "", fmt.Errorf("edit: %w", err)
	}
	return fmt.Sprintf("edited %s", args.Path), nil
}

// Call applies a unified diff patch to the file.
func (t *PatchTool) Call(ctx context.Context, raw json.RawMessage) (any, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	args, err := tools.DecodeArguments[patchArguments](raw)
	if err != nil {
		return "", err
	}
	if args.Path == "" {
		return "", fmt.Errorf("%w: path is required", tools.ErrInvalidArguments)
	}
	if args.Patch == "" {
		return "", fmt.Errorf("%w: patch is required", tools.ErrInvalidArguments)
	}
	path := tools.ResolvePath(t.cwd, args.Path)
	info, err := os.Stat(path)
	if err != nil {
		return "", fmt.Errorf("edit_patch: %w", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("edit_patch: %w", err)
	}
	updated, err := applyUnifiedPatch(string(data), args.Patch)
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(path, []byte(updated), info.Mode().Perm()); err != nil {
		return "", fmt.Errorf("edit_patch: %w", err)
	}
	return fmt.Sprintf("patched %s", args.Path), nil
}
