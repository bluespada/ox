package agent

import "github.com/bluespada/ox/internal/protocol"

// Status is the phase one agent is in.
type Status uint8

const (
	// StatusIdle means no turn runs.
	StatusIdle Status = iota
	// StatusBusy means a turn runs.
	StatusBusy
)

// Entry is one transcript row the agent recorded.
type Entry struct {
	Role     string
	Text     string
	ToolName string
	ToolID   string
	IsError  bool
}

// CompactionState is the compaction progress of one agent.
type CompactionState struct {
	Running  bool
	FailedAt int
	Cycles   uint64
}

// State is the whole state of one agent. The actor owns it: Apply is its only
// writer and every mutation arrives as a Message.
type State struct {
	ID          ID
	ParentID    ID
	SessionID   string
	Status      Status
	Model       string
	Effort      string
	Entries     []Entry
	Queue       *OrderedQueue
	Usage       protocol.Usage
	TurnUsage   protocol.Usage
	ContextUsed int
	Compaction  CompactionState
}
