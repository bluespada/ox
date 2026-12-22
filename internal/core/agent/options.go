package agent

// Options configure the agent loop.
type Options struct {
	// Tools are advertised to the model and dispatched on tool calls.
	Tools []Tool
	// OnStep runs after one request produces a completed step.
	OnStep func(step Step) error
	// MaxOutputChars bounds the text of one tool result sent to the provider.
	// Zero uses DefaultMaxOutputChars; negative disables the limit.
	MaxOutputChars int
}
