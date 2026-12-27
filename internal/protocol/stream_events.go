package protocol

// Stream event types carried by Event.Type. They are untyped strings so a
// provider stream can fill Event.Type directly and consumers can compare the
// field against these constants.
const (
	EventTextDelta        = "app.text_delta"
	EventReasoningDelta   = "app.reasoning_delta"
	EventUsage            = "app.usage"
	EventToolCall         = "app.tool_call"
	EventToolCallStart    = "app.tool_call_start"
	EventToolCallEnd      = "app.tool_call_end"
	EventToolCallCanceled = "app.tool_call_canceled"
	EventDone             = "app.done"
	EventError            = "app.error"
)
