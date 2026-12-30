package protocol

// Transcript row kinds, matching the client's render rows.
const (
	TranscriptUser       = "user"
	TranscriptAssistant  = "assistant"
	TranscriptReasoning  = "reasoning"
	TranscriptTool       = "tool"
	TranscriptNotice     = "notice"
	TranscriptCompaction = "compaction"
)

// Notice levels label the tone of a notice row: a status line, a caution, or
// a failure.
const (
	NoticeInfo  = "info"
	NoticeWarn  = "warn"
	NoticeError = "error"
)

// AgentRef identifies the live agent a client acquired by its session ID. Seq
// is the session channel sequence when the agent was acquired: a client
// subscribing from it receives only events published after acquisition, so an
// already-replayed transcript is not duplicated by the ring. Model and Effort
// are the session's saved selection, empty when the session follows the
// configured defaults.
type AgentRef struct {
	SessionID string `json:"sessionId"`
	Seq       uint64 `json:"seq,omitempty"`
	Model     string `json:"model,omitempty"`
	Effort    string `json:"effort,omitempty"`
}

// TranscriptItem is one transcript row replayed when a client attaches to an
// agent. Kind is one of the Transcript* constants; Name is the tool name for
// tool rows. ThinkingMs on a reasoning row is how long the model thought,
// ToolMs on a tool row is how long the call ran, and TurnMs on the turn's last
// row is the whole turn's elapsed time.
type TranscriptItem struct {
	Kind         string `json:"kind"`
	Level        string `json:"level,omitempty"`
	Name         string `json:"name,omitempty"`
	Text         string `json:"text,omitempty"`
	Args         string `json:"args,omitempty"`
	TokensBefore int64  `json:"tokensBefore,omitempty"`
	TokensAfter  int64  `json:"tokensAfter,omitempty"`
	ThinkingMs   int64  `json:"thinkingMs,omitempty"`
	ToolMs       int64  `json:"toolMs,omitempty"`
	TurnMs       int64  `json:"turnMs,omitempty"`
}

// TranscriptView is the replayed state of one session: its rows and, when a
// turn is still running, that turn's live status so an attaching screen can
// restore the indicator without waiting for events it missed.
type TranscriptView struct {
	Items []TranscriptItem `json:"items"`
	Turn  *TurnStatus      `json:"turn,omitempty"`
	// Compaction is the compaction still running when the view was built, so
	// an attaching screen restores the compaction indicator live events would
	// have built.
	Compaction *CompactionStatus `json:"compaction,omitempty"`
	// Queue is the prompts still waiting behind the running turn, oldest
	// first, so a restored screen shows the same queue the live events built.
	Queue []string `json:"queue,omitempty"`
	// Usage is the session's persisted totals and the running turn's usage,
	// so an attaching screen restores the status line and indicator without
	// replaying every event.
	Usage UsageState `json:"usage"`
}

// CompactionStatus is the snapshot of a compaction that is still running: the
// indicator label reason and the unix millisecond it started.
type CompactionStatus struct {
	Reason    string `json:"reason,omitempty"`
	StartedMs int64  `json:"startedMs,omitempty"`
}

// TurnStatus is the snapshot of a session's running turn: the indicator
// status label, the turn's token totals, and the unix millisecond the turn
// started.
type TurnStatus struct {
	Status    string `json:"status,omitempty"`
	Input     int    `json:"input,omitempty"`
	Output    int    `json:"output,omitempty"`
	StartedMs int64  `json:"startedMs,omitempty"`
}
