package protocol

// ConfigPayload is the payload of config change and error events.
type ConfigPayload struct {
	FileCWD  string `json:"fileCwd,omitempty"`
	Revision uint64 `json:"revision,omitempty"`
	Error    string `json:"error,omitempty"`
}

// ThemePayload is the payload of a theme switch.
type ThemePayload struct {
	Name     string `json:"name,omitempty"`
	Revision uint64 `json:"revision,omitempty"`
}

// ModelPayload is a session's resolved model ref and effort level: the reply
// of the SetModel action and the payload of the TopicModelChanged event.
type ModelPayload struct {
	Model  string `json:"model,omitempty"`
	Effort string `json:"effort,omitempty"`
}
