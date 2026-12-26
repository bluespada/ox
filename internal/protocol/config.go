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

// ModelPayload is the payload of a model or effort switch: TopicModelSet
// carries Model and TopicEffortSet carries Effort.
type ModelPayload struct {
	Model  string `json:"model,omitempty"`
	Effort string `json:"effort,omitempty"`
}
