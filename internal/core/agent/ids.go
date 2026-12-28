package agent

// ID is a session ID: one conversation's durable identity, used as the
// identity of the live agent running it. There is no separate agent ID.
type ID string

// String returns the ID in its canonical form.
func (id ID) String() string { return string(id) }
