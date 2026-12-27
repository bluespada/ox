package protocol

// Skill is one invocable skill shown by the $skill completion source: the
// name, without its sigil, and its short description.
type Skill struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}
