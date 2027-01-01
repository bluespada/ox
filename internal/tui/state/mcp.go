package state

import (
	"github.com/bluespada/ranch"

	"github.com/bluespada/ox/internal/protocol"
)

// MCP pages in navigation order. Back walks server and deferred and tools
// to list, and Esc on list closes the picker.
const (
	MCPPageList = iota
	MCPPageServer
	MCPPageDeferred
	MCPPageTools
)

// MCPRow is one selectable row on the current page. Kind names the action
// Enter runs; Tool carries the raw tool name on tool rows.
type MCPRow struct {
	Label  string
	Detail string
	Kind   string
	Tool   string
}

// MCPState is the /mcp picker state. All holds the last fetched servers;
// Rows and Header are rebuilt outside Render whenever they change, so
// Render only formats them. The selected row lives in the picker's cursor.
type MCPState struct {
	Open         bool
	Page         int
	Server       string
	Query        string
	All          []protocol.MCPServerSummary
	Rows         []MCPRow
	Header       []string
	Loading      bool
	Error        string
	Confirm      bool
	TokenFor     string
	ConfirmLabel string
}

// MCP is the package-level /mcp picker store.
var MCP = ranch.NewStore(MCPState{})
