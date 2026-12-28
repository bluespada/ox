package protocol

// Transcript row kinds, matching the client's render rows.
const (
	TranscriptUser      = "user"
	TranscriptAssistant = "assistant"
	TranscriptReasoning = "reasoning"
	TranscriptTool      = "tool"
)

// AgentRef identifies the live agent a client acquired by its session ID. Seq
// is the session channel sequence when the agent was acquired: a client
// subscribing from it receives only events published after acquisition, so an
// already-replayed transcript is not duplicated by the ring.
type AgentRef struct {
	SessionID string `json:"sessionId"`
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
