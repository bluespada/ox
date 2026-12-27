package protocol

// MentionFile is one file candidate for the @mention completion, relative to
// the agent's working directory with forward slashes.
type MentionFile struct {
	Path string `json:"path"`
}
