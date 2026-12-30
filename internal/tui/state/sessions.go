package state

import (
	"github.com/bluespada/ranch"

	"github.com/bluespada/ox/internal/protocol"
)

// SessionsState is the /resume picker state: whether the picker is open, the
// active scope tab (0 this folder, 1 all workspaces), the query filter, every
// row last fetched from the server, the rows visible for the tab and query,
// Loading while a fetch is in flight so the picker shows a progress line
// instead of an empty list, and Error when the last fetch failed. The selected
// row lives in the picker's cursor store.
//
// All holds the server's full list; Items is filtered from it on the client,
// so switching scope or changing the query never refetches.
type SessionsState struct {
	Open    bool
	Tab     int
	Query   string
	All     []protocol.SessionSummary
	Items   []protocol.SessionSummary
	Loading bool
	Error   string
}

// Sessions is the package-level /resume picker store. The picker is one per
// screen and rarely written, like Completions.
var Sessions = ranch.NewStore(SessionsState{})
