package state

import (
	"github.com/bluespada/ranch"

	"github.com/bluespada/ox/internal/protocol"
)

// MCP pages. Back returns to the page the user came from: the picker keeps
// one entry per page it descended through, so Esc on the tools page opened
// from Deferred lands on Deferred and Esc on the one opened from the server
// page lands there. Esc on the first page closes the picker.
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
	Open bool
	Page int
	// Trail is the page stack back walks. Open pushes the first page and every
	// descent pushes the page it left; Esc pops one entry.
	Trail        []int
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
