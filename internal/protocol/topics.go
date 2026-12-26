package protocol

// Topic names one event kind inside a channel.
type Topic string

const (
	TopicTurnStart        Topic = "app.turn_start"
	TopicTurnEnd          Topic = "app.turn_end"
	TopicTurnCanceled     Topic = "app.turn_canceled"
	TopicTextDelta        Topic = "app.text_delta"
	TopicReasoningDelta   Topic = "app.reasoning_delta"
	TopicToolCallStart    Topic = "app.tool_call_start"
	TopicToolCallEnd      Topic = "app.tool_call_end"
	TopicToolCallCanceled Topic = "app.tool_call_canceled"
	TopicQueueEnqueued    Topic = "app.queue_enqueued"
	TopicQueueDelivered   Topic = "app.queue_delivered"
	TopicQueueDropped     Topic = "app.queue_dropped"
	TopicQueueCleared     Topic = "app.queue_cleared"

	TopicCompactionStart  Topic = "app.session_compact_start"
	TopicCompactionResult Topic = "app.session_compact_result"
	TopicCompactionError  Topic = "app.session_compact_error"
	TopicCompactionEnd    Topic = "app.session_compact_end"

	TopicConfigChanged Topic = "app.setting_changed"
	TopicConfigError   Topic = "app.setting_error"
	TopicThemeChanged  Topic = "app.theme_changed"
	TopicModelChanged  Topic = "app.model_changed"
	TopicModelSet      Topic = "app.model_set"
	TopicEffortSet     Topic = "app.effort_set"
	TopicCompact       Topic = "app.session_compact_request"

	TopicSessionsPicker Topic = "app.sessions_picker"
	TopicSessionNew     Topic = "app.session_new"
	TopicAgentClose     Topic = "app.agent_close"

	TopicCWDSet     Topic = "app.cwd_set"
	TopicCWDChanged Topic = "app.cwd_changed"

	TopicError Topic = "app.error"
)
