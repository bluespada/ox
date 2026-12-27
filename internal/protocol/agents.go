package protocol

// Transcript row kinds, matching the client's render rows.
const (
	TranscriptUser      = "user"
	TranscriptAssistant = "assistant"
	TranscriptReasoning = "reasoning"
	TranscriptTool      = "tool"
)

// AgentRef identifies one agent in the daemon's pool and the session it is
// bound to, if any. Seq is the agent channel sequence when the agent was
// acquired: a client subscribing from it receives only events published after
// acquisition, so an already-replayed transcript is not duplicated by the ring.
type AgentRef struct {
	ID        string `json:"id"`
	SessionID string `json:"sessionId,omitempty"`
	Seq       uint64 `json:"seq,omitempty"`
}

// TranscriptItem is one transcript row replayed when a client attaches to an
// agent. Kind is one of the Transcript* constants; Name is the tool name for
// tool rows.
type TranscriptItem struct {
	Kind string `json:"kind"`
	Name string `json:"name,omitempty"`
	Text string `json:"text,omitempty"`
	Args string `json:"args,omitempty"`
}
