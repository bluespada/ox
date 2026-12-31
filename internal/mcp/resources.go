package mcp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/bluespada/ox/internal/protocol"
	"github.com/bluespada/ox/internal/tools"
)

// Resource tool names. They reach every connected server that advertises
// resources, so a model trained on these names can use them unchanged.
const (
	ListResourcesTool    = "list_mcp_resources"
	ListResourceTplsTool = "list_mcp_resource_templates"
	ReadResourceTool     = "read_mcp_resource"
)

func (m *Manager) resourceTool(name, desc string, params []protocol.Property) tools.FunctionDefinition {
	return tools.FunctionDefinition{
		Name:         name,
		Description:  desc,
		Parameters:   params,
		Deferred:     true,
		Returns:      protocol.String(),
		RenderCall:   RenderCall,
		RenderResult: RenderResult,
		RenderMeta:   RenderMeta,
	}
}

func stringProp(name, desc string, required bool) protocol.Property {
	v := protocol.String()
	v.Description = desc
	return protocol.Property{Name: name, Description: desc, Required: required, Value: v}
}

// newListResources builds one of the two listing tools. templates selects the
// resource template listing instead of the resource listing.
func (m *Manager) newListResources(templates bool) tools.Function {
	name, key, desc := ListResourcesTool, "resources", "Lists resources provided by MCP servers."
	if templates {
		name, key = ListResourceTplsTool, "resourceTemplates"
		desc = "Lists resource templates provided by MCP servers."
	}
	params := []protocol.Property{
		stringProp("server", "MCP server name. Omit to list every server with resources.", false),
		stringProp("cursor", "Opaque cursor from a previous call with the same server; omit for the first page.", false),
	}
	return &resourceTool{
		mgr:  m,
		name: name,
		def:  m.resourceTool(name, desc, params),
		call: func(ctx context.Context, args map[string]any) (any, error) {
			server, _ := args["server"].(string)
			cursor, _ := args["cursor"].(string)
			return m.listResources(ctx, server, cursor, key, templates)
		},
	}
}

// newReadResource builds the read tool.
func (m *Manager) newReadResource() tools.Function {
	params := []protocol.Property{
		stringProp("server", "MCP server name exactly as configured. Must match the 'server' field returned by list_mcp_resources.", true),
		stringProp("uri", "Resource URI to read. Must be one of the URIs returned by list_mcp_resources.", true),
	}
	return &resourceTool{
		mgr:  m,
		name: ReadResourceTool,
		def:  m.resourceTool(ReadResourceTool, "Read a specific resource from an MCP server given the server name and resource URI.", params),
		call: func(ctx context.Context, args map[string]any) (any, error) {
			server, _ := args["server"].(string)
			uri, _ := args["uri"].(string)
			return m.readResource(ctx, server, uri)
		},
	}
}

// resourceTool adapts one resource tool to a codemode Function.
type resourceTool struct {
	mgr  *Manager
	name string
	def  tools.FunctionDefinition
	call func(context.Context, map[string]any) (any, error)
}

func (t *resourceTool) Definition() tools.FunctionDefinition { return t.def }

func (t *resourceTool) Call(ctx context.Context, raw json.RawMessage) (any, error) {
	var args map[string]any
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &args); err != nil {
			return nil, fmt.Errorf("%w: %w", tools.ErrInvalidArguments, err)
		}
	}
	out, err := t.call(ctx, args)
	if err != nil {
		logScope.Warnf("resource tool=%q err=%q", t.name, t.mgr.opts.Redactor.Text(err.Error()))
		return nil, err
	}
	return out, nil
}

// resourceServers lists the connected servers that advertise resources, in
// name order.
func (m *Manager) resourceServers() []string {
	v := m.view.Load()
	if v == nil {
		return nil
	}
	var names []string
	for i := range v.states {
		if v.states[i].Status == StatusConnected && v.states[i].HasResources {
			names = append(names, v.states[i].Name)
		}
	}
	sortStrings(names)
	return names
}

// listResources lists one page of one server, or every page of every server.
func (m *Manager) listResources(ctx context.Context, server, cursor, key string, templates bool) (string, error) {
	if server != "" {
		page, err := m.pageFor(ctx, server, cursor, templates)
		if err != nil {
			return "", err
		}
		out, _ := json.Marshal(map[string]any{"server": server, key: itemsOrEmpty(page.Items), "nextCursor": page.Next})
		return string(out), nil
	}
	if cursor != "" {
		return "", fmt.Errorf("cursor can only be used when a server is specified")
	}
	items := []map[string]any{}
	var errs []map[string]string
	for _, name := range m.resourceServers() {
		page, err := m.pageFor(ctx, name, "", templates)
		if err != nil {
			errs = append(errs, map[string]string{"server": name, "error": err.Error()})
			continue
		}
		items = append(items, page.Items...)
	}
	payload := map[string]any{key: items}
	if len(errs) > 0 {
		payload["errors"] = errs
	}
	out, _ := json.Marshal(payload)
	return string(out), nil
}

// itemsOrEmpty keeps an empty listing an empty array rather than null.
func itemsOrEmpty(items []map[string]any) []map[string]any {
	if items == nil {
		return []map[string]any{}
	}
	return items
}

// pageFor reads one page of resources or templates from one server.
func (m *Manager) pageFor(ctx context.Context, server, cursor string, templates bool) (resourcePage, error) {
	if !m.isResourceServer(server) {
		return resourcePage{}, m.noResourcesError(server)
	}
	session, err := m.Acquire(ctx, server)
	if err != nil {
		return resourcePage{}, err
	}
	page, err := pageResources(ctx, session, cursor, templates)
	if err != nil {
		return resourcePage{}, err
	}
	for i := range page.Items {
		page.Items[i]["server"] = server
	}
	return page, nil
}

type resourcePage struct {
	Items []map[string]any
	Next  string
}

func pageResources(ctx context.Context, session *sdkmcp.ClientSession, cursor string, templates bool) (resourcePage, error) {
	var page resourcePage
	if templates {
		res, err := session.ListResourceTemplates(ctx, &sdkmcp.ListResourceTemplatesParams{Cursor: cursor})
		if err != nil {
			return page, err
		}
		page.Next = res.NextCursor
		for _, item := range res.ResourceTemplates {
			if isMCPAppResource(item.URITemplate, item.MIMEType) {
				continue
			}
			page.Items = append(page.Items, map[string]any{
				"uriTemplate": item.URITemplate,
				"name":        item.Name,
				"title":       item.Title,
				"description": item.Description,
				"mimeType":    item.MIMEType,
			})
		}
		return page, nil
	}
	res, err := session.ListResources(ctx, &sdkmcp.ListResourcesParams{Cursor: cursor})
	if err != nil {
		return page, err
	}
	page.Next = res.NextCursor
	for _, item := range res.Resources {
		if isMCPAppResource(item.URI, item.MIMEType) {
			continue
		}
		page.Items = append(page.Items, map[string]any{
			"uri":         item.URI,
			"name":        item.Name,
			"title":       item.Title,
			"description": item.Description,
			"mimeType":    item.MIMEType,
			"size":        item.Size,
		})
	}
	return page, nil
}

// isMCPAppResource reports whether an entry is a UI-only MCP app resource.
func isMCPAppResource(uri, mimeType string) bool {
	if strings.HasPrefix(uri, "ui://") {
		return true
	}
	return strings.Contains(mimeType, "profile=\"mcp-app\"") || strings.Contains(mimeType, "profile=mcp-app")
}

func (m *Manager) isResourceServer(name string) bool {
	for _, candidate := range m.resourceServers() {
		if candidate == name {
			return true
		}
	}
	return false
}

func (m *Manager) noResourcesError(server string) error {
	names := m.resourceServers()
	msg := fmt.Sprintf("MCP server %q has no resources", server)
	if len(names) > 0 {
		msg += ". Servers with resources: " + strings.Join(names, ", ")
	}
	return fmt.Errorf("%s", msg)
}

// readResource reads one resource and returns its text contents.
func (m *Manager) readResource(ctx context.Context, server, uri string) (string, error) {
	if server == "" {
		return "", fmt.Errorf("server must be provided")
	}
	if uri == "" {
		return "", fmt.Errorf("uri must be provided")
	}
	if !m.isResourceServer(server) {
		return "", m.noResourcesError(server)
	}
	session, err := m.Acquire(ctx, server)
	if err != nil {
		return "", err
	}
	res, err := session.ReadResource(ctx, &sdkmcp.ReadResourceParams{URI: uri})
	if err != nil {
		return "", err
	}
	return resourceText(uri, res.Contents), nil
}

func resourceText(uri string, contents []*sdkmcp.ResourceContents) string {
	if len(contents) == 0 {
		return fmt.Sprintf("Resource %s is empty.", uri)
	}
	parts := make([]string, 0, len(contents))
	for _, c := range contents {
		prefix := ""
		if len(contents) > 1 {
			prefix = c.URI + ":\n"
		}
		if c.Text != "" {
			parts = append(parts, prefix+c.Text)
			continue
		}
		parts = append(parts, prefix+fmt.Sprintf("[binary %s, %d bytes base64]", c.MIMEType, len(base64.StdEncoding.EncodeToString(c.Blob))))
	}
	return strings.Join(parts, "\n")
}

var _ tools.Function = (*resourceTool)(nil)
