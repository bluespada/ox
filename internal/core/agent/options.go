package agent

import "time"

// Options configure the agent loop.
type Options struct {
	// ParentID names the agent that spawned this one. Empty marks a root
	// agent; subagents set it to their parent so they can be tracked together.
	ParentID ID
	// Tools are advertised to the model and dispatched on tool calls.
	Tools []ModelTool
	// OnStep runs after one request produces a completed step.
	OnStep func(step Step) error
	// MaxOutputChars bounds the text of one tool result sent to the provider.
	// Zero uses DefaultMaxOutputChars; negative disables the limit.
	MaxOutputChars int
	// Steering holds messages injected before the next provider request. Nil
	// disables steering.
	Steering *Queue
	// FollowUp holds messages delivered when the loop would otherwise stop.
	// Nil disables follow-up.
	FollowUp *Queue
	// OnDelivered reports each queued message the loop injected, with mode
	// "steer" or "followup".
	OnDelivered func(mode, text string)
	// Now is the clock for tool call durations; nil uses time.Now.
	Now func() time.Time
}
