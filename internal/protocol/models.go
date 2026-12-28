package protocol

// ModelInfo is one configured model and the effort levels it offers. An empty
// Efforts means the model accepts every level in EffortLevels.
type ModelInfo struct {
	Ref     string   `json:"ref"`
	Name    string   `json:"name,omitempty"`
	Efforts []string `json:"efforts,omitempty"`
}
