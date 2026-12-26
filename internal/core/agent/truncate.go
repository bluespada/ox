package agent

import (
	"github.com/bluespada/ox/internal/protocol"
	"github.com/bluespada/ox/internal/runtime"
)

// limitToolMessages copies messages with each tool result text capped at
// maxChars. The input slice and its messages are never modified so the
// transcript keeps the full result for the next turn.
func limitToolMessages(messages []protocol.Message, maxChars int) []protocol.Message {
	out := make([]protocol.Message, len(messages))
	copy(out, messages)
	for i := range out {
		if out[i].Role != protocol.RoleTool || out[i].Text == "" {
			continue
		}
		out[i].Text = runtime.LimitToolOutput(out[i].Text, maxChars).(string)
	}
	return out
}
