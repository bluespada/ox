package config

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/bluespada/ox/internal/util/resolve"
)

// Transport names how one MCP server is reached.
type Transport string

const (
	TransportStdio Transport = "stdio"
	TransportHTTP  Transport = "http"
)

// DefaultMCPTimeoutMs is the connect budget when none is declared.
const DefaultMCPTimeoutMs = 30000

// DefaultMCPRequestTimeoutMs is the per-request budget when none is declared.
const DefaultMCPRequestTimeoutMs = 60000

// ProtocolAuto negotiates the version: initialize first, server/discover only
// when the server rejects it, which keeps older servers from hanging.
const ProtocolAuto = "auto"

// ProtocolStateless2026 is the stateless MCP revision without the initialize
// handshake, selected with protocol: "2026-07-28".
const ProtocolStateless2026 = "2026-07-28"

// MCPServer is one normalized mcp.json entry. Env, Headers and APIKey hold
// references, never resolved secrets: expansions stay literal until the MCP
// layer expands them at connect time.
type MCPServer struct {
	Name        string
	Transport   Transport
	Command     string
	Args        []string
	Cwd         string
	Env         map[string]string
	URL         string
	Headers     map[string]string
	OAuth       bool
	OAuthConfig *MCPOAuth
	APIKey      string
	Enabled     bool
	TimeoutMs   int
	// RequestTimeoutMs bounds one request after the connection is open.
	RequestTimeoutMs int
	// Protocol is auto or the stateless 2026-07-28 revision.
	Protocol string
	// AuthProvider names the ox provider whose credential is sent as bearer
	// for a remote server.
	AuthProvider string
	Description  string
	// DeferredAll and DeferredTools encode the deferred field: absent and
	// true mean all deferred, false means none, an object overrides per
	// tool with unlisted tools staying deferred.
	DeferredAll   bool
	DeferredTools map[string]bool
	HasDeferred   bool
	Scope         Scope
	Source        string
}

// DeferredFor reports whether tool is deferred for this server.
func (s *MCPServer) DeferredFor(tool string) bool {
	if v, ok := s.DeferredTools[tool]; ok {
		return v
	}
	return s.DeferredAll
}

// CredentialID is the auth record this server's key is stored under.
func (s *MCPServer) CredentialID() string { return "mcp:" + s.Name }

// MCPPath is one mcp.json layer, lowest first.
type MCPPath struct {
	Path    string
	Project bool
}

// SkippedMCP is one entry refused by name.
type SkippedMCP struct {
	Name   string
	Reason string
	Source string
}

// MCPResult is one merged load across layers.
type MCPResult struct {
	Servers  []MCPServer
	Skipped  []SkippedMCP
	Warnings []string
}

// Find returns the merged server named name.
func (r *MCPResult) Find(name string) (*MCPServer, bool) {
	for i := range r.Servers {
		if r.Servers[i].Name == name {
			return &r.Servers[i], true
		}
	}
	return nil, false
}

// Enabled lists the servers that connect.
func (r *MCPResult) Enabled() []*MCPServer {
	var out []*MCPServer
	for i := range r.Servers {
		if r.Servers[i].Enabled {
			out = append(out, &r.Servers[i])
		}
	}
	return out
}

// DefaultMCPPaths returns every mcp.json layer, lowest first, mirroring
// skills.Dirs: home .agents then .ox, then project-root .agents then .ox,
// then cwd .agents then .ox. A later entry replaces the same-named one.
func DefaultMCPPaths(cwd string) ([]MCPPath, error) {
	r, err := resolve.Default()
	if err != nil {
		return nil, err
	}
	var paths []MCPPath
	seen := map[string]bool{}
	add := func(path string, project bool) {
		if path != "" && !seen[path] {
			seen[path] = true
			paths = append(paths, MCPPath{Path: path, Project: project})
		}
	}
	home := r.HomeDir()
	for i, base := range resolve.ResourceBases(home, cwd) {
		project := i != 0 || home == "" || base != home
		for _, dir := range resolve.ResourceDirs(base) {
			add(filepath.Join(dir, "mcp.json"), project)
		}
	}
	if len(paths) == 0 {
		add(r.MCPFile(), false)
	}
	return paths, nil
}

type rawMCPServer struct {
	Type             string                     `json:"type"`
	Command          json.RawMessage            `json:"command"`
	Args             []json.RawMessage          `json:"args"`
	Env              map[string]json.RawMessage `json:"env"`
	Environment      map[string]json.RawMessage `json:"environment"`
	Cwd              string                     `json:"cwd"`
	URL              string                     `json:"url"`
	Headers          map[string]json.RawMessage `json:"headers"`
	OAuth            json.RawMessage            `json:"oauth"`
	APIKey           json.RawMessage            `json:"api_key"`
	Auth             json.RawMessage            `json:"auth"`
	Enabled          *bool                      `json:"enabled"`
	Timeout          *int                       `json:"timeout"`
	TimeoutMs        *int                       `json:"timeoutMs"`
	RequestTimeoutMs *int                       `json:"requestTimeoutMs"`
	Protocol         string                     `json:"protocol"`
	Description      string                     `json:"description"`
	Deferred         json.RawMessage            `json:"deferred"`
}

// LoadMCPFiles reads layers lowest to highest; a later entry replaces the
// same-named one wholesale. Missing files are absence. A malformed file
// warns while other layers still load. Invalid entries land in Skipped.
func LoadMCPFiles(paths []MCPPath) MCPResult {
	var res MCPResult
	byName := map[string]MCPServer{}
	for _, p := range paths {
		scope := ScopeGlobal
		if p.Project {
			scope = ScopeProject
		}
		valid, skipped, warnings := loadMCPFile(p.Path, scope)
		res.Warnings = append(res.Warnings, warnings...)
		res.Skipped = append(res.Skipped, skipped...)
		for i := range valid {
			byName[valid[i].Name] = valid[i]
		}
	}
	names := make([]string, 0, len(byName))
	for n := range byName {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		res.Servers = append(res.Servers, byName[n])
	}
	return res
}

func loadMCPFile(path string, scope Scope) ([]MCPServer, []SkippedMCP, []string) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil, nil
		}
		return nil, nil, []string{fmt.Sprintf("config: read %s: %v", path, err)}
	}
	if strings.TrimSpace(string(raw)) == "" {
		return nil, nil, nil
	}
	var file map[string]json.RawMessage
	if err := json.Unmarshal(raw, &file); err != nil {
		return nil, nil, []string{fmt.Sprintf("config: parse %s: %v", path, err)}
	}
	// Files that wrap their servers nest them under "mcpServers". Unwrap when
	// that is the only key; mixed files keep every entry flat (including a
	// server literally named mcpServers, which then fails validation).
	if len(file) == 1 {
		if wrapped, ok := file["mcpServers"]; ok {
			var inner map[string]json.RawMessage
			if err := json.Unmarshal(wrapped, &inner); err == nil {
				file = inner
			}
		}
	}
	names := make([]string, 0, len(file))
	for n := range file {
		names = append(names, n)
	}
	sort.Strings(names)
	var valid []MCPServer
	var skipped []SkippedMCP
	for _, name := range names {
		srv, err := normalizeMCPServer(name, file[name], scope, path)
		if err != nil {
			skipped = append(skipped, SkippedMCP{Name: name, Reason: err.Error(), Source: path})
			continue
		}
		valid = append(valid, srv)
	}
	return valid, skipped, nil
}

func normalizeMCPServer(name string, raw json.RawMessage, scope Scope, source string) (MCPServer, error) {
	if err := ValidateMCPServerName(name); err != nil {
		return MCPServer{}, err
	}
	var decl rawMCPServer
	if err := json.Unmarshal(raw, &decl); err != nil {
		return MCPServer{}, fmt.Errorf("decode: %w", err)
	}
	deferredAll, deferredTools, hasDeferred, err := parseDeferred(decl.Deferred)
	if err != nil {
		return MCPServer{}, err
	}
	oauthOn, oauthCfg, err := parseMCPOAuth(decl.OAuth)
	if err != nil {
		return MCPServer{}, err
	}
	authProvider, err := parseMCPAuthProvider(decl.Auth)
	if err != nil {
		return MCPServer{}, err
	}
	protocol, err := parseMCPProtocol(decl.Protocol)
	if err != nil {
		return MCPServer{}, err
	}
	env := stringMap(firstNonNilMap(decl.Env, decl.Environment))
	headers := stringMap(decl.Headers)
	command, cmdArgs := parseMCPCommand(decl.Command, decl.Args)
	timeoutMs := DefaultMCPTimeoutMs
	if decl.TimeoutMs != nil {
		timeoutMs = *decl.TimeoutMs
	} else if decl.Timeout != nil {
		timeoutMs = *decl.Timeout
	}
	if timeoutMs <= 0 {
		return MCPServer{}, fmt.Errorf("timeout %d: want a positive millisecond budget", timeoutMs)
	}
	requestTimeoutMs := DefaultMCPRequestTimeoutMs
	if decl.RequestTimeoutMs != nil {
		requestTimeoutMs = *decl.RequestTimeoutMs
	}
	if requestTimeoutMs <= 0 {
		return MCPServer{}, fmt.Errorf("requestTimeoutMs %d: want a positive millisecond budget", requestTimeoutMs)
	}
	transport, err := resolveMCPTransport(decl.Type, command, strings.TrimSpace(decl.URL))
	if err != nil {
		return MCPServer{}, err
	}
	srv := MCPServer{
		Name: name, Transport: transport, Command: command, Args: cmdArgs,
		Cwd: strings.TrimSpace(decl.Cwd), Env: env, URL: strings.TrimSpace(decl.URL),
		Headers: headers, APIKey: rawMCPString(decl.APIKey),
		OAuth: oauthOn, OAuthConfig: oauthCfg,
		AuthProvider: authProvider,
		Enabled:      decl.Enabled == nil || *decl.Enabled,
		TimeoutMs:    timeoutMs, RequestTimeoutMs: requestTimeoutMs,
		Protocol:    protocol,
		Description: strings.TrimSpace(decl.Description),
		DeferredAll: deferredAll, DeferredTools: deferredTools,
		HasDeferred: hasDeferred,
		Scope:       scope,
		Source:      source,
	}
	if err := validateMCPServer(&srv); err != nil {
		return MCPServer{}, err
	}
	if transport == TransportStdio {
		srv.URL, srv.Headers, srv.OAuthConfig, srv.AuthProvider = "", nil, nil, ""
	} else {
		srv.Command, srv.Args, srv.Env, srv.Cwd = "", nil, nil, ""
	}
	return srv, nil
}

func validateMCPServer(srv *MCPServer) error {
	switch srv.Transport {
	case TransportStdio:
		if strings.TrimSpace(srv.Command) == "" {
			return fmt.Errorf("a stdio server needs a command")
		}
	case TransportHTTP:
		u, err := url.Parse(srv.URL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return fmt.Errorf("url %q: want an absolute http or https url", srv.URL)
		}
		if srv.AuthProvider != "" && !isSecureOrLoopback(srv.URL) {
			return fmt.Errorf("auth.provider %q: the credential is sent to url %q, which must be https or loopback http", srv.AuthProvider, srv.URL)
		}
	default:
		return fmt.Errorf("transport %q is not supported: use stdio or http", srv.Transport)
	}
	return validateMCPOAuth(srv.OAuthConfig)
}

// ValidateMCPServerName accepts names that sanitize to a stable opcode
// namespace: letters, digits, dash, underscore, dot; never empty.
func ValidateMCPServerName(name string) error {
	if name == "" {
		return fmt.Errorf("server name is empty")
	}
	for _, r := range name {
		ok := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r == '.'
		if !ok {
			return fmt.Errorf("server name %q: want letters, digits, dash, underscore, or dot", name)
		}
	}
	return nil
}

func parseDeferred(raw json.RawMessage) (all bool, tools map[string]bool, has bool, err error) {
	if len(raw) == 0 {
		return true, nil, false, nil
	}
	var b bool
	if json.Unmarshal(raw, &b) == nil {
		return b, nil, true, nil
	}
	var obj map[string]bool
	if json.Unmarshal(raw, &obj) == nil && obj != nil {
		return true, obj, true, nil
	}
	return true, nil, true, fmt.Errorf("deferred: want a boolean or an object of booleans")
}

func resolveMCPTransport(declared, command, rawURL string) (Transport, error) {
	switch strings.ToLower(strings.TrimSpace(declared)) {
	case "stdio", "local", "command":
		return TransportStdio, nil
	case "http", "remote", "streamable-http", "streamablehttp":
		return TransportHTTP, nil
	case "":
		switch {
		case rawURL != "":
			return TransportHTTP, nil
		case command != "":
			return TransportStdio, nil
		default:
			return "", fmt.Errorf("declares neither a command nor a url")
		}
	default:
		return "", fmt.Errorf("type %q is not supported: use stdio or http", declared)
	}
}

func parseMCPCommand(rawCommand json.RawMessage, rawArgs []json.RawMessage) (cmd string, args []string) {
	for _, a := range rawArgs {
		args = append(args, rawMCPString(a))
	}
	if len(rawCommand) == 0 || string(rawCommand) == "null" {
		return "", args
	}
	var parts []string
	if json.Unmarshal(rawCommand, &parts) == nil {
		if len(parts) == 0 {
			return "", args
		}
		return parts[0], append(append([]string{}, parts[1:]...), args...)
	}
	return rawMCPString(rawCommand), args
}

func stringMap(in map[string]json.RawMessage) map[string]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = rawMCPString(v)
	}
	return out
}

func rawMCPString(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	return strings.TrimSpace(string(raw))
}

func firstNonNilMap(a, b map[string]json.RawMessage) map[string]json.RawMessage {
	if a != nil {
		return a
	}
	return b
}

// UpsertMCPServer validates srv the way a loaded entry is validated, then
// writes it into the file at path, replacing any same-named entry.
func UpsertMCPServer(path string, srv *MCPServer) error {
	if err := ValidateMCPServerName(srv.Name); err != nil {
		return err
	}
	if srv.TimeoutMs <= 0 {
		srv.TimeoutMs = DefaultMCPTimeoutMs
	}
	if srv.Transport == "" {
		if srv.URL != "" {
			srv.Transport = TransportHTTP
		} else {
			srv.Transport = TransportStdio
		}
	}
	if err := validateMCPServer(srv); err != nil {
		return fmt.Errorf("mcp: %q: %w", srv.Name, err)
	}
	obj, err := readRawObject(path)
	if err != nil {
		return err
	}
	entry, err := json.Marshal(mcpEntryJSON(srv))
	if err != nil {
		return fmt.Errorf("config: encode mcp server: %w", err)
	}
	servers, wrapped := mcpServersObject(obj)
	servers[srv.Name] = entry
	if wrapped {
		outer, err := json.Marshal(servers)
		if err != nil {
			return fmt.Errorf("config: encode mcp servers: %w", err)
		}
		obj["mcpServers"] = outer
	}
	return writeRawObject(path, obj)
}

// DeleteMCPServer removes one entry. Absence is not an error.
func DeleteMCPServer(path, name string) error {
	obj, err := readRawObject(path)
	if err != nil {
		return err
	}
	servers, wrapped := mcpServersObject(obj)
	if _, ok := servers[name]; !ok {
		return nil
	}
	delete(servers, name)
	if wrapped {
		outer, err := json.Marshal(servers)
		if err != nil {
			return fmt.Errorf("config: encode mcp servers: %w", err)
		}
		obj["mcpServers"] = outer
	}
	return writeRawObject(path, obj)
}

func mcpEntryJSON(srv *MCPServer) map[string]any {
	entry := map[string]any{}
	switch srv.Transport {
	case TransportHTTP:
		entry["type"] = "http"
		entry["url"] = srv.URL
		if len(srv.Headers) > 0 {
			entry["headers"] = srv.Headers
		}
	default:
		entry["type"] = "stdio"
		entry["command"] = srv.Command
		if len(srv.Args) > 0 {
			entry["args"] = srv.Args
		}
		if len(srv.Env) > 0 {
			entry["env"] = srv.Env
		}
		if srv.Cwd != "" {
			entry["cwd"] = srv.Cwd
		}
	}
	if !srv.Enabled {
		entry["enabled"] = false
	}
	if srv.TimeoutMs > 0 && srv.TimeoutMs != DefaultMCPTimeoutMs {
		entry["timeoutMs"] = srv.TimeoutMs
	}
	if srv.Description != "" {
		entry["description"] = srv.Description
	}
	if srv.APIKey != "" {
		entry["api_key"] = srv.APIKey
	}
	if srv.RequestTimeoutMs > 0 && srv.RequestTimeoutMs != DefaultMCPRequestTimeoutMs {
		entry["requestTimeoutMs"] = srv.RequestTimeoutMs
	}
	if srv.Protocol != "" && srv.Protocol != ProtocolAuto {
		entry["protocol"] = srv.Protocol
	}
	if srv.AuthProvider != "" {
		entry["auth"] = map[string]any{"provider": srv.AuthProvider}
	}
	switch {
	case !srv.OAuth:
		entry["oauth"] = false
	case srv.OAuthConfig != nil:
		entry["oauth"] = mcpOAuthJSON(srv.OAuthConfig)
	}
	if len(srv.DeferredTools) > 0 {
		entry["deferred"] = srv.DeferredTools
	} else if srv.HasDeferred {
		entry["deferred"] = srv.DeferredAll
	}
	return entry
}

// mcpOAuthJSON writes the oauth object back with only the options that are set.
func mcpOAuthJSON(o *MCPOAuth) map[string]any {
	entry := map[string]any{}
	if o.ClientID != "" {
		entry["clientId"] = o.ClientID
	}
	if o.ClientSecret != "" {
		entry["clientSecret"] = o.ClientSecret
	}
	if o.CallbackPort > 0 {
		entry["callbackPort"] = o.CallbackPort
	}
	if o.CallbackURL != "" {
		entry["callbackUrl"] = o.CallbackURL
	}
	if o.Scope != "" {
		entry["scope"] = o.Scope
	}
	if o.ClientName != "" {
		entry["clientName"] = o.ClientName
	}
	if o.ClientRegistration != "" && o.ClientRegistration != OAuthRegistrationAuto {
		entry["clientRegistration"] = o.ClientRegistration
	}
	if o.AuthServerMetadataURL != "" {
		entry["authServerMetadataUrl"] = o.AuthServerMetadataURL
	}
	return entry
}
