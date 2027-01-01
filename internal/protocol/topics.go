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
	TopicToolCall         Topic = "app.tool_call"
	TopicToolCallError    Topic = "app.tool_call_error"
	TopicToolCallResult   Topic = "app.tool_call_result"

	TopicToolBefore   Topic = "app.tool_before"
	TopicToolStart    Topic = "app.tool_start"
	TopicToolEnd      Topic = "app.tool_end"
	TopicToolError    Topic = "app.tool_error"
	TopicToolCanceled Topic = "app.tool_canceled"
	TopicToolAfter    Topic = "app.tool_after"
	TopicToolCancel   Topic = "app.tool_cancel"
	TopicTaskSignal   Topic = "app.task_signal"
	TopicDone         Topic = "app.done"
	TopicInputSubmit  Topic = "app.input_submit"
	TopicUserMessage  Topic = "app.user_message"
	TopicUsage        Topic = "app.usage"

	TopicMessageStart      Topic = "app.message_start"
	TopicMessageEnd        Topic = "app.message_end"
	TopicAssistantStart    Topic = "app.assitant_start"
	TopicAssistantEnd      Topic = "app.assitant_end"
	TopicSessionStart      Topic = "app.session_start"
	TopicSessionEnd        Topic = "app.session_end"
	TopicSettingWrite      Topic = "app.setting_write"
	TopicSettingLoad       Topic = "app.setting_load"
	TopicResourceDiscovery Topic = "app.resource_discovery"
	TopicReload            Topic = "app.reload"
	// TopicMCPState carries the whole MCP server list whenever any server's
	// status, tools, auth, or deferral changes.
	TopicMCPState Topic = "app.mcp_state"

	TopicQueueEnqueued  Topic = "app.queue_enqueued"
	TopicQueueDelivered Topic = "app.queue_delivered"
	TopicQueueDropped   Topic = "app.queue_dropped"
	TopicQueueCleared   Topic = "app.queue_cleared"
	TopicQueueState     Topic = "app.queue_state"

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
	TopicMCPPicker      Topic = "app.mcp_picker"
	TopicSessionNew     Topic = "app.session_new"
	TopicAgentClose     Topic = "app.agent_close"
	TopicClientExit     Topic = "app.client_exit"

	TopicCWDSet     Topic = "app.cwd_set"
	TopicCWDChanged Topic = "app.cwd_changed"

	TopicError Topic = "app.error"

	TopicLogLine Topic = "app.log_line"
)
