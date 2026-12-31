package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/bluespada/ox/internal/protocol"
	"github.com/bluespada/ox/internal/tools"
	"github.com/bluespada/ox/internal/util/bm25"
)

// ToolsSearchName is the built-in opcode that searches registered tools.
const ToolsSearchName = "tools_search"

// FunctionInfo is one function match returned by tools_search.
type FunctionInfo struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Call        string `json:"call"`
	Example     string `json:"example,omitempty"`
}

// FunctionRegistry holds the tools bound as codemode opcodes and a BM25
// index over their definitions for the built-in tools_search opcode.
type FunctionRegistry struct {
	list   []tools.Function
	byName map[string]tools.Function
	index  *bm25.Index
}

// NewFunctionRegistry returns an empty registry.
func NewFunctionRegistry() *FunctionRegistry {
	return &FunctionRegistry{byName: map[string]tools.Function{}}
}

// Register adds or replaces a tool by definition name.
func (r *FunctionRegistry) Register(tool tools.Function) {
	if tool == nil {
		return
	}
	name := tool.Definition().Name
	if r.byName == nil {
		r.byName = map[string]tools.Function{}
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
	logScope.Debugf("register tool=%s", name)
}

// Unregister removes one tool by name. Absence is not an error.
func (r *FunctionRegistry) Unregister(name string) {
	if r == nil {
		return
	}
	if _, ok := r.byName[name]; !ok {
		return
	}
	delete(r.byName, name)
	for i := range r.list {
		if r.list[i].Definition().Name == name {
			r.list = append(r.list[:i], r.list[i+1:]...)
			break
		}
	}
	r.index = nil
}

// List returns every registered tool in registration order.
func (r *FunctionRegistry) List() []tools.Function {
	if r == nil {
		return nil
	}
	return append([]tools.Function(nil), r.list...)
}

// Advertised returns the non-deferred functions in registration order:
// the ones the system prompt injects as available-function-call entries.
func (r *FunctionRegistry) Advertised() []tools.Function {
	if r == nil {
		return nil
	}
	var out []tools.Function
	for _, tool := range r.list {
		if !tool.Definition().Deferred {
			out = append(out, tool)
		}
	}
	return out
}

// Lookup returns one registered tool by name.
func (r *FunctionRegistry) Lookup(name string) (tools.Function, bool) {
	if r == nil {
		return nil, false
	}
	tool, ok := r.byName[name]
	return tool, ok
}

// Search ranks registered tools against query with BM25 and returns at most
// limit matches.
func (r *FunctionRegistry) Search(query string, limit int) []FunctionInfo {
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
	out := make([]FunctionInfo, 0, len(results))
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
		out = append(out, FunctionInfo{
			Name:        definition.Name,
			Description: definition.Description,
			Call:        FunctionSignature(&definition),
			Example:     example,
		})
	}
	return out
}

func (r *FunctionRegistry) rebuildIndex() {
	docs := make([]bm25.Document, 0, len(r.list))
	for _, tool := range r.list {
		definition := tool.Definition()
		docs = append(docs, bm25.Document{ID: definition.Name, Text: searchableText(&definition)})
	}
	index, err := bm25.New(docs, bm25.DefaultOptions())
	if err != nil {
		r.index = nil
		return
	}
	r.index = index
}

func searchableText(definition *tools.FunctionDefinition) string {
	var builder strings.Builder
	builder.WriteString(definition.Name)
	builder.WriteByte(' ')
	builder.WriteString(definition.Description)
	for i := range definition.Parameters {
		parameter := &definition.Parameters[i]
		builder.WriteByte(' ')
		builder.WriteString(parameter.Name)
		builder.WriteByte(' ')
		builder.WriteString(parameter.Description)
	}
	return builder.String()
}

// ToolsSearchFunctionDefinition returns the definition of the built-in
// tools_search opcode. It carries no renderers: the tool row falls back to
// its display name and raw result.
func ToolsSearchFunctionDefinition() tools.FunctionDefinition {
	return tools.FunctionDefinition{
		Name:        ToolsSearchName,
		Description: "Search registered tools by keyword and return matching names, descriptions, call signatures, and examples. Call inside codemode with await. Query needs words of at least two characters and limit defaults to 5.",
		Parameters: []protocol.Property{
			protocol.Required("query", "What you want to do.", protocol.String()),
			protocol.Optional("limit", "Maximum number of results (default 5).", protocol.Integer()),
		},
		Returns: protocol.Array(protocol.Object(
			protocol.Required("name", "Tool name.", protocol.String()),
			protocol.Optional("description", "What the tool does.", protocol.String()),
			protocol.Required("call", "Call signature with parameter and return types.", protocol.String()),
			protocol.Optional("example", "Example call.", protocol.String()),
		)),
	}
}

type toolsSearchArguments struct {
	Query string `json:"query"`
	Limit int    `json:"limit"`
}

type toolsSearchFunction struct {
	registry *FunctionRegistry
}

func (t *toolsSearchFunction) Definition() tools.FunctionDefinition {
	return ToolsSearchFunctionDefinition()
}

func (t *toolsSearchFunction) Call(ctx context.Context, raw json.RawMessage) (any, error) {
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
