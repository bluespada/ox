package agent

// Options configure the agent loop.
type Options struct {
	// Tools are advertised to the model and dispatched on tool calls.
	Tools []Tool
}
