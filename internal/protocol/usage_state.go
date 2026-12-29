package protocol

// UsageState is the session and running-turn usage a status line and indicator
// need. Session totals persist across compaction; ContextUsed is the active
// context size, reset when a compaction supersedes the earlier messages.
type UsageState struct {
	Session       Usage `json:"session,omitempty"`
	Turn          Usage `json:"turn,omitempty"`
	ContextUsed   int   `json:"contextUsed,omitempty"`
	ContextWindow int   `json:"contextWindow,omitempty"`
	Turns         int   `json:"turns,omitempty"`
	// CWD is the session's working directory, which differs from the client's
	// launch directory when a stored session is resumed from elsewhere.
	CWD string `json:"cwd,omitempty"`
}

// SessionContextTokens reports the tokens the last response counted in the
// active context: input plus cached reads and writes. Output is excluded
// because it is not re-sent on the next request.
func SessionContextTokens(u Usage) int {
	return u.Input + u.CacheRead + u.CacheWrite
}
