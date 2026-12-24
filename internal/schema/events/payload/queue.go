package payload

// Queue modes carried by QueuePayload.
const (
	ModeSteer    = "steer"
	ModeFollowUp = "followup"
)

// QueuePayload describes one queued-message lifecycle event.
type QueuePayload struct {
	// Agent is the ID of the agent the queue belongs to.
	Agent  string `json:"agent,omitempty"`
	Text   string `json:"text"`
	Mode   string `json:"mode,omitempty"`
	Reason string `json:"reason,omitempty"`
}
