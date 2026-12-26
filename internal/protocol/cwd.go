package protocol

// CWDPayload is the working directory of a session. The first client that
// opens a session sets it; every other client attached to that session adopts
// it. TopicCWDSet requests a change and TopicCWDChanged broadcasts the new
// value to every attached client.
type CWDPayload struct {
	CWD      string `json:"cwd"`
	Revision uint64 `json:"revision,omitempty"`
}
