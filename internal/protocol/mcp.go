package protocol

// MCPServerSummary is one row of the MCP manager: what the server is, how it
// connects, how it authenticates, and what state it is in.
// MCPToolSummary is one tool a connected server offers, by its raw name.
type MCPToolSummary struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Deferred    bool   `json:"deferred,omitempty"`
}

type MCPServerSummary struct {
	Name          string           `json:"name"`
	Status        string           `json:"status"`
	ToolCount     int              `json:"toolCount,omitempty"`
	Error         string           `json:"error,omitempty"`
	Target        string           `json:"target,omitempty"`
	File          string           `json:"file,omitempty"`
	Protocol      string           `json:"protocol,omitempty"`
	HasResources  bool             `json:"hasResources,omitempty"`
	AuthMethod    string           `json:"authMethod,omitempty"`
	SignedIn      bool             `json:"signedIn,omitempty"`
	AuthSource    string           `json:"authSource,omitempty"`
	AuthScope     string           `json:"authScope,omitempty"`
	Transport     string           `json:"transport,omitempty"`
	Scope         string           `json:"scope,omitempty"`
	Description   string           `json:"description,omitempty"`
	Enabled       bool             `json:"enabled"`
	DeferredAll   bool             `json:"deferredAll,omitempty"`
	Tools         []MCPToolSummary `json:"tools,omitempty"`
	DeferredTools map[string]bool  `json:"deferredTools,omitempty"`
	AuthURL       string           `json:"authUrl,omitempty"`
}

// MCP actions an operator can send for one server.
const (
	MCPActionReconnect   = "reconnect"
	MCPActionSetEnabled  = "set_enabled"
	MCPActionSetDeferred = "set_deferred"
	MCPActionRemove      = "remove"
	MCPActionSetToken    = "set_token"
	MCPActionSignIn      = "sign_in"
)

// MCPAddSpec is one server to add through the MCPAdd RPC.
type MCPAddSpec struct {
	Name          string
	URL           string
	Command       string
	Args          []string
	Env           map[string]string
	Headers       map[string]string
	Cwd           string
	Description   string
	DeferredAll   bool
	HasDeferred   bool
	DeferredTools map[string]bool
	Enabled       bool
	Scope         string
}
