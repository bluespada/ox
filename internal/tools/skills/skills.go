// Package skills provides the skills_search and skills_read tools.
//
// skills_search ranks discovered skills with BM25 over their names and
// descriptions. skills_read returns the full SKILL.md content of one skill.
package skills

import (
	"context"
	"encoding/json"
	"fmt"
	"os"

	skillcore "github.com/bluespada/ox/internal/core/skills"
	schemaruntime "github.com/bluespada/ox/internal/schema/runtime"
	schematools "github.com/bluespada/ox/internal/schema/tools"
	"github.com/bluespada/ox/internal/tools"
)

// Tool names exposed to the model.
const (
	SearchName = "skills_search"
	ReadName   = "skills_read"
)

// SearchResult is one ranked skill returned by skills_search.
type SearchResult struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Path        string `json:"path"`
}

type searchArguments struct {
	Query string `json:"query"`
	Limit int    `json:"limit"`
}

type readArguments struct {
	Name string `json:"name"`
}

// New returns the skills_search and skills_read tools backed by registry.
func New(registry *skillcore.Registry) []tools.Tool {
	return []tools.Tool{
		&searchTool{registry: registry},
		&readTool{registry: registry},
	}
}

type searchTool struct {
	registry *skillcore.Registry
}

type readTool struct {
	registry *skillcore.Registry
}

// Definition returns the skills_search tool schema.
func (t *searchTool) Definition() schematools.Tool {
	return schematools.Tool{
		Name:        SearchName,
		Description: "Search available skills by keyword and return matching names, descriptions, and paths. Use skills_read to load a matching skill.",
		Parameters: []schemaruntime.Property{
			schemaruntime.Required("query", "What kind of task you need instructions for.", schemaruntime.String()),
			schemaruntime.Optional("limit", "Maximum number of results (default 5).", schemaruntime.Integer()),
		},
		Returns: schemaruntime.Array(schemaruntime.Object(
			schemaruntime.Required("name", "Skill name.", schemaruntime.String()),
			schemaruntime.Optional("description", "Skill description.", schemaruntime.String()),
			schemaruntime.Required("path", "Path to the skill file.", schemaruntime.String()),
		)),
	}
}

// Definition returns the skills_read tool schema.
func (t *readTool) Definition() schematools.Tool {
	return schematools.Tool{
		Name:        ReadName,
		Description: "Read the full content of a skill by name.",
		Parameters: []schemaruntime.Property{
			schemaruntime.Required("name", "Skill name returned by skills_search.", schemaruntime.String()),
		},
		Returns: schemaruntime.String(),
	}
}

// Call searches the skill registry.
func (t *searchTool) Call(ctx context.Context, raw json.RawMessage) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	args, err := tools.DecodeArguments[searchArguments](raw)
	if err != nil {
		return nil, err
	}
	if args.Query == "" {
		return nil, fmt.Errorf("%w: query is required", tools.ErrInvalidArguments)
	}
	limit := args.Limit
	if limit <= 0 {
		limit = 5
	}
	matches := t.registry.Search(args.Query, limit)
	out := make([]SearchResult, 0, len(matches))
	for _, skill := range matches {
		if !skill.ModelInvocation {
			continue
		}
		out = append(out, SearchResult{
			Name:        skill.Name,
			Description: skill.Description,
			Path:        skill.Path,
		})
	}
	return out, nil
}

// Call reads one skill file by name.
func (t *readTool) Call(ctx context.Context, raw json.RawMessage) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	args, err := tools.DecodeArguments[readArguments](raw)
	if err != nil {
		return nil, err
	}
	if args.Name == "" {
		return nil, fmt.Errorf("%w: name is required", tools.ErrInvalidArguments)
	}
	skill, ok := t.registry.Lookup(args.Name)
	if !ok {
		return nil, fmt.Errorf("skills_read: unknown skill %q", args.Name)
	}
	data, err := os.ReadFile(skill.Path)
	if err != nil {
		return nil, fmt.Errorf("skills_read: %w", err)
	}
	return string(data), nil
}
