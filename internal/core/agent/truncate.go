package agent

import (
	"github.com/bluespada/ox/internal/core/runtime"
	"github.com/bluespada/ox/internal/schema/transport"
)

// limitToolMessages copies messages with each tool result text capped at
// maxChars. The input slice and its messages are never modified so the
// transcript keeps the full result for the next turn.
func limitToolMessages(messages []transport.Message, maxChars int) []transport.Message {
	out := make([]transport.Message, len(messages))
	copy(out, messages)
	for i := range out {
		if out[i].Role != transport.RoleTool || out[i].Text == "" {
			continue
		}
		out[i].Text = runtime.LimitToolOutput(out[i].Text, maxChars).(string)
	}
	return out
}
