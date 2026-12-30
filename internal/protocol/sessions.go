package protocol

// SessionSummary is one row of the resume picker.
type SessionSummary struct {
	ID      string `json:"id"`
	CWD     string `json:"cwd,omitempty"`
	Title   string `json:"title,omitempty"`
	Preview string `json:"preview,omitempty"`
	Age     string `json:"age,omitempty"`
	Entries int    `json:"entries,omitempty"`
	Turns   int    `json:"turns,omitempty"`
	Model   string `json:"model,omitempty"`
	Effort  string `json:"effort,omitempty"`
}

// SessionPickerPayload is the payload of a session picker event: opening,
// closing, or updating the picker's rows.
type SessionPickerPayload struct {
	Open     bool             `json:"open"`
	Tab      int              `json:"tab,omitempty"`
	Query    string           `json:"query,omitempty"`
	Selected int              `json:"selected,omitempty"`
	Items    []SessionSummary `json:"items,omitempty"`
}
