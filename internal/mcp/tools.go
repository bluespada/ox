package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/bluespada/ox/internal/config"
	"github.com/bluespada/ox/internal/protocol"
	"github.com/bluespada/ox/internal/tools"
)

// toolFn adapts one MCP server tool to a codemode Function. It asks for a
// session on every call, so a call after a drop dials the server again.
type toolFn struct {
	server   string
	tool     string
	acquire  func(context.Context) (*sdkmcp.ClientSession, error)
	def      tools.FunctionDefinition
	redactor *Redactor
}

func (f *toolFn) Definition() tools.FunctionDefinition { return f.def }

func (f *toolFn) Call(ctx context.Context, raw json.RawMessage) (any, error) {
	var args map[string]any
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &args); err != nil {
			return nil, fmt.Errorf("%w: %w", tools.ErrInvalidArguments, err)
		}
	}
	if args == nil {
		args = map[string]any{}
	}
	started := time.Now()
	session, err := f.acquire(ctx)
	if err != nil {
		logScope.Warnf("call server=%q tool=%q elapsed=%s err=%q", f.server, f.tool, time.Since(started).Round(time.Millisecond), f.redactor.Text(err.Error()))
		return nil, fmt.Errorf("mcp__%s__%s: %w", f.server, f.tool, err)
	}
	res, err := session.CallTool(ctx, &sdkmcp.CallToolParams{Name: f.tool, Arguments: args})
	if err != nil {
		logScope.Warnf("call server=%q tool=%q elapsed=%s err=%q", f.server, f.tool, time.Since(started).Round(time.Millisecond), f.redactor.Text(err.Error()))
		return nil, fmt.Errorf("mcp__%s__%s: %w", f.server, f.tool, err)
	}
	text := renderContent(res)
	if res.IsError {
		logScope.Warnf("call server=%q tool=%q elapsed=%s tool-error bytes=%d", f.server, f.tool, time.Since(started).Round(time.Millisecond), len(text))
		return nil, fmt.Errorf("mcp__%s__%s: %s", f.server, f.tool, text)
	}
	logScope.Debugf("call server=%q tool=%q elapsed=%s bytes=%d", f.server, f.tool, time.Since(started).Round(time.Millisecond), len(text))
	return text, nil
}

// FunctionsFor lists one session's tools and adapts each to a Function.
func FunctionsFor(ctx context.Context, cfg *config.MCPServer, session *sdkmcp.ClientSession, redactor *Redactor) ([]tools.Function, error) {
	fns, _, err := listTools(ctx, cfg, session, staticSession(session), redactor)
	return fns, err
}

func staticSession(session *sdkmcp.ClientSession) func(context.Context) (*sdkmcp.ClientSession, error) {
	return func(context.Context) (*sdkmcp.ClientSession, error) { return session, nil }
}

// listTools lists one server's tools over the session the acquirer returns. It
// also reports whether the server advertises resources, and skips the tool
// list when the server has no tools capability.
func listTools(ctx context.Context, cfg *config.MCPServer, session *sdkmcp.ClientSession, acquire func(context.Context) (*sdkmcp.ClientSession, error), redactor *Redactor) ([]tools.Function, bool, error) {
	if session == nil {
		return nil, false, fmt.Errorf("mcp: server %q: no session", cfg.Name)
	}
	hasResources := false
	if res := session.InitializeResult(); res != nil && res.Capabilities != nil {
		hasResources = res.Capabilities.Resources != nil
		if res.Capabilities.Tools == nil {
			return nil, hasResources, nil
		}
	}
	result, err := session.ListTools(ctx, nil)
	if err != nil {
		return nil, hasResources, fmt.Errorf("mcp: server %q: list tools: %w", cfg.Name, err)
	}
	if redactor == nil {
		redactor = NewRedactor()
	}
	var out []tools.Function
	seen := map[string]bool{}
	for _, tool := range result.Tools {
		if tool == nil || strings.TrimSpace(tool.Name) == "" {
			continue
		}
		name := ToolOpcode(cfg.Name, tool.Name)
		if seen[name] {
			name = name + "_" + ShortHash(cfg.Name+"|"+tool.Name)
		}
		seen[name] = true
		out = append(out, newToolFn(cfg, tool, name, acquire, redactor))
	}
	return out, hasResources, nil
}

func newToolFn(cfg *config.MCPServer, tool *sdkmcp.Tool, opcode string, acquire func(context.Context) (*sdkmcp.ClientSession, error), redactor *Redactor) tools.Function {
	desc := strings.TrimSpace(tool.Description)
	if desc == "" {
		desc = "Tool " + tool.Name + " exposed by the " + cfg.Name + " MCP server."
	}
	return &toolFn{
		server: cfg.Name, tool: tool.Name, acquire: acquire, redactor: redactor,
		def: tools.FunctionDefinition{
			Name:         opcode,
			Description:  desc,
			Parameters:   schemaParams(tool.InputSchema),
			Deferred:     cfg.DeferredFor(tool.Name),
			Returns:      protocol.String(),
			Examples:     []tools.Example{{Title: "call", Code: opcode + "({...})"}},
			RenderCall:   RenderCall,
			RenderResult: RenderResult,
			RenderMeta:   RenderMeta,
		},
	}
}

// schemaParams converts an MCP tool InputSchema to protocol properties.
// Nested shapes pass through as Any; top-level scalars keep their kind.
func schemaParams(schema any) []protocol.Property {
	if schema == nil {
		return nil
	}
	raw, err := json.Marshal(schema)
	if err != nil {
		return nil
	}
	var doc struct {
		Properties map[string]json.RawMessage `json:"properties"`
		Required   []string                   `json:"required"`
	}
	if json.Unmarshal(raw, &doc) != nil || len(doc.Properties) == 0 {
		return nil
	}
	required := map[string]bool{}
	for _, r := range doc.Required {
		required[r] = true
	}
	names := make([]string, 0, len(doc.Properties))
	for n := range doc.Properties {
		names = append(names, n)
	}
	// Preserve declaration order is lost in a map; sort for determinism.
	// MCP clients re-list on reconnect, so order churn is acceptable.
	sortStrings(names)
	var out []protocol.Property
	for _, name := range names {
		out = append(out, protocolProperty(name, doc.Properties[name], required[name]))
	}
	return out
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}

func protocolProperty(name string, raw json.RawMessage, required bool) protocol.Property {
	var doc struct {
		Type        string `json:"type"`
		Description string `json:"description"`
		Default     any    `json:"default"`
		Enum        []any  `json:"enum"`
	}
	_ = json.Unmarshal(raw, &doc)
	v := valueForKind(doc.Type)
	if doc.Description != "" {
		v.Description = doc.Description
	}
	if len(doc.Enum) > 0 {
		v.Enum = doc.Enum
	}
	return protocol.Property{Name: name, Description: doc.Description, Required: required, Value: withDefault(&v, doc.Default)}
}

func withDefault(v *protocol.Value, def any) protocol.Value {
	if def != nil {
		v.Default = def
	}
	return *v
}

func valueForKind(kind string) protocol.Value {
	switch kind {
	case "string":
		return protocol.String()
	case "boolean":
		return protocol.Boolean()
	case "integer":
		return protocol.Integer()
	case "number":
		return protocol.Number()
	case "array":
		return protocol.Array(protocol.Any())
	case "object":
		return protocol.Object()
	default:
		return protocol.Any()
	}
}

func renderContent(res *sdkmcp.CallToolResult) string {
	if res == nil {
		return ""
	}
	var parts []string
	for _, c := range res.Content {
		switch v := c.(type) {
		case *sdkmcp.TextContent:
			parts = append(parts, v.Text)
		default:
			parts = append(parts, "["+contentKind(c)+"]")
		}
	}
	if len(parts) == 0 && res.StructuredContent != nil {
		if raw, err := json.Marshal(res.StructuredContent); err == nil {
			parts = append(parts, string(raw))
		}
	}
	return strings.Join(parts, "\n")
}

func contentKind(c sdkmcp.Content) string {
	switch c.(type) {
	case *sdkmcp.ImageContent:
		return "image"
	case *sdkmcp.AudioContent:
		return "audio"
	case *sdkmcp.ResourceLink:
		return "resource link"
	default:
		return "content"
	}
}
