package agent

import "github.com/bluespada/ox/internal/schema/transport"

// Message is one input to the agent state machine. Each concrete type is a
// member of the closed union Apply understands.
type Message interface{ isMessage() }

// SubmitMsg starts a turn, or queues the prompt as steering when a turn runs
// or the gate refused it.
type SubmitMsg struct {
	Prompt  string
	Allowed bool
}

// EnqueueMsg appends text with the given mode.
type EnqueueMsg struct {
	Text string
	Mode string
}

// CancelMsg stops the running turn and returns queued messages to the draft.
// Done, when non-nil, is closed after the cancel is applied.
type CancelMsg struct {
	Done chan struct{}
}

// DeliveredMsg records that the agent injected a queued message.
type DeliveredMsg struct {
	Mode string
	Text string
}

// StepDoneMsg records one completed transcript row.
type StepDoneMsg struct{ Entry Entry }

// TurnEndMsg releases the turn with its error.
type TurnEndMsg struct{ Err error }

// UsageMsg records one response's usage.
type UsageMsg struct {
	Usage         *transport.Usage
	ContextWindow int
}

// CompactionStartMsg marks a compaction in flight.
type CompactionStartMsg struct{ Reason string }

// CompactionResultMsg marks a successful compaction and clears the failure
// watermark.
type CompactionResultMsg struct{ Reason string }

// CompactionFailedMsg marks a failed compaction and records the context size
// it failed at for threshold runs.
type CompactionFailedMsg struct {
	Reason string
	Tokens int
}

// SetModelMsg records the runtime model choice.
type SetModelMsg struct{ Ref string }

// SetEffortMsg records the runtime effort choice.
type SetEffortMsg struct{ Level string }

// ResumeMsg records the resumed session ID.
type ResumeMsg struct{ SessionID string }

// NewSessionMsg clears the session state.
type NewSessionMsg struct{}

// ShutdownMsg asks the owner loop to stop.
type ShutdownMsg struct{}

// FlushMsg asks for every queued message joined oldest first.
type FlushMsg struct{ Reply chan flushedQueue }

type flushedQueue struct {
	Text string
	OK   bool
}

// DrainMsg hands the turn loop the messages queued for one mode.
type DrainMsg struct {
	Mode  string
	Reply chan []string
}

// TurnAgentMsg publishes the Agent the current turn runs, so Cancel can stop
// it.
type TurnAgentMsg struct{ Agent *Agent }

func (SubmitMsg) isMessage()           {}
func (EnqueueMsg) isMessage()          {}
func (CancelMsg) isMessage()           {}
func (DeliveredMsg) isMessage()        {}
func (StepDoneMsg) isMessage()         {}
func (TurnEndMsg) isMessage()          {}
func (UsageMsg) isMessage()            {}
func (CompactionStartMsg) isMessage()  {}
func (CompactionResultMsg) isMessage() {}
func (CompactionFailedMsg) isMessage() {}
func (SetModelMsg) isMessage()         {}
func (SetEffortMsg) isMessage()        {}
func (ResumeMsg) isMessage()           {}
func (NewSessionMsg) isMessage()       {}
func (ShutdownMsg) isMessage()         {}
func (FlushMsg) isMessage()            {}
func (DrainMsg) isMessage()            {}
func (TurnAgentMsg) isMessage()        {}
