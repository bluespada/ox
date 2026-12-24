package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	schemaruntime "github.com/bluespada/ox/internal/schema/runtime"
	schematools "github.com/bluespada/ox/internal/schema/tools"
	"github.com/bluespada/ox/internal/tools"
	"github.com/bluespada/ox/internal/util/bm25"
)

// ToolsSearchName is the built-in opcode that searches registered tools.
const ToolsSearchName = "tools_search"

// ToolInfo is one tool match returned by tools_search.
type ToolInfo struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Call        string `json:"call"`
	Example     string `json:"example,omitempty"`
}

// ToolRegistry holds the tools bound as codemode opcodes and a BM25 index
// over their definitions for the built-in tools_search opcode.
type ToolRegistry struct {
	list   []tools.Tool
	byName map[string]tools.Tool
	index  *bm25.Index
}

// NewToolRegistry returns an empty registry.
func NewToolRegistry() *ToolRegistry {
	return &ToolRegistry{byName: map[string]tools.Tool{}}
}

// Register adds or replaces a tool by definition name.
func (r *ToolRegistry) Register(tool tools.Tool) {
	if tool == nil {
		return
	}
	name := tool.Definition().Name
	if r.byName == nil {
		r.byName = map[string]tools.Tool{}
	}
	if _, exists := r.byName[name]; !exists {
		r.list = append(r.list, tool)
	} else {
		for i := range r.list {
			if r.list[i].Definition().Name == name {
				r.list[i] = tool
				break
			}
		}
	}
	r.byName[name] = tool
	r.index = nil
}

// List returns every registered tool in registration order.
func (r *ToolRegistry) List() []tools.Tool {
	if r == nil {
		return nil
	}
	return append([]tools.Tool(nil), r.list...)
}

// Lookup returns one registered tool by name.
func (r *ToolRegistry) Lookup(name string) (tools.Tool, bool) {
	if r == nil {
		return nil, false
	}
	tool, ok := r.byName[name]
	return tool, ok
}

// Search ranks registered tools against query with BM25 and returns at most
// limit matches.
func (r *ToolRegistry) Search(query string, limit int) []ToolInfo {
	if r == nil || limit <= 0 || len(r.list) == 0 {
		return nil
	}
	if r.index == nil {
		r.rebuildIndex()
	}
	if r.index == nil {
		return nil
	}
	results := r.index.Search(query, limit)
	out := make([]ToolInfo, 0, len(results))
	for _, result := range results {
		tool, ok := r.byName[result.ID]
		if !ok {
			continue
		}
		definition := tool.Definition()
		example := ""
		if len(definition.Examples) > 0 {
			example = definition.Examples[0].Code
		}
		out = append(out, ToolInfo{
			Name:        definition.Name,
			Description: definition.Description,
			Call:        ToolSignature(definition),
			Example:     example,
		})
	}
	return out
}

func (r *ToolRegistry) rebuildIndex() {
	docs := make([]bm25.Document, 0, len(r.list))
	for _, tool := range r.list {
		definition := tool.Definition()
		docs = append(docs, bm25.Document{ID: definition.Name, Text: searchableText(definition)})
	}
	index, err := bm25.New(docs, bm25.DefaultOptions())
	if err != nil {
		r.index = nil
		return
	}
	r.index = index
}

func searchableText(definition schematools.Tool) string {
	var builder strings.Builder
	builder.WriteString(definition.Name)
	builder.WriteByte(' ')
	builder.WriteString(definition.Description)
	for _, parameter := range definition.Parameters {
		builder.WriteByte(' ')
		builder.WriteString(parameter.Name)
		builder.WriteByte(' ')
		builder.WriteString(parameter.Description)
	}
	return builder.String()
}

// ToolsSearchDefinition returns the definition of the built-in tools_search
// opcode.
func ToolsSearchDefinition() schematools.Tool {
	return schematools.Tool{
		Name:        ToolsSearchName,
		Description: "Search available tools by keyword and return matching tool names, descriptions, and call signatures. Use it to discover tools that are not listed in the prompt.",
		Parameters: []schemaruntime.Property{
			schemaruntime.Required("query", "What you want to do.", schemaruntime.String()),
			schemaruntime.Optional("limit", "Maximum number of results (default 5).", schemaruntime.Integer()),
		},
		Returns: schemaruntime.Array(schemaruntime.Object(
			schemaruntime.Required("name", "Tool name.", schemaruntime.String()),
			schemaruntime.Optional("description", "What the tool does.", schemaruntime.String()),
			schemaruntime.Required("call", "Call signature with parameter and return types.", schemaruntime.String()),
			schemaruntime.Optional("example", "Example call.", schemaruntime.String()),
		)),
	}
}

type toolsSearchArguments struct {
	Query string `json:"query"`
	Limit int    `json:"limit"`
}

type toolsSearchTool struct {
	registry *ToolRegistry
}

func (t *toolsSearchTool) Definition() schematools.Tool {
	return ToolsSearchDefinition()
}

func (t *toolsSearchTool) Call(ctx context.Context, raw json.RawMessage) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	args, err := tools.DecodeArguments[toolsSearchArguments](raw)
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
	return t.registry.Search(args.Query, limit), nil
}
