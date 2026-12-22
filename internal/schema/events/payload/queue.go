package payload

// Queue modes carried by QueuePayload.
const (
	ModeSteer    = "steer"
	ModeFollowUp = "followup"
)

// QueuePayload describes one queued-message lifecycle event.
type QueuePayload struct {
	Text   string `json:"text"`
	Mode   string `json:"mode,omitempty"`
	Reason string `json:"reason,omitempty"`
}
