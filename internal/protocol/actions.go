package protocol

// ActionPayload carries an optional action argument. Nil payload is valid for
// actions that take none, such as closing the current agent.
type ActionPayload struct {
	Reason string `json:"reason,omitempty"`
}
