package sessions

import "github.com/bluespada/ox/internal/protocol"

// TranscriptRows projects stored entries into the transcript rows a screen
// renders: user prompts, assistant text, reasoning, tool calls with their
// results, notices, and compaction summaries. It is the single projection the
// replay view and the compaction row count both read.
func TranscriptRows(entries []Entry) []protocol.TranscriptItem {
	items := make([]protocol.TranscriptItem, 0, len(entries))
	toolAt := map[string]int{}
	for i := range entries {
		entry := &entries[i]
		if entry.Type == KindNotice {
			items = append(items, protocol.TranscriptItem{Kind: protocol.TranscriptNotice, Level: entry.Level, Text: entry.Text})
			continue
		}
		if entry.Compaction != nil {
			items = append(items, protocol.TranscriptItem{Kind: protocol.TranscriptCompaction, Text: entry.Compaction.Summary, TokensBefore: int64(entry.Compaction.TokensBefore), TokensAfter: int64(entry.Compaction.TokensAfter)})
			continue
		}
		if entry.Type != KindMessage || entry.Message == nil {
			continue
		}
		msg := entry.Message
		switch msg.Role {
		case protocol.RoleUser:
			if msg.Text != "" {
				items = append(items, protocol.TranscriptItem{Kind: protocol.TranscriptUser, Text: msg.Text})
			}
		case protocol.RoleAssistant:
			if msg.Reasoning != "" {
				items = append(items, protocol.TranscriptItem{Kind: protocol.TranscriptReasoning, Text: msg.Reasoning, ThinkingMs: entry.ThinkingMs})
			}
			if msg.Text != "" {
				items = append(items, protocol.TranscriptItem{Kind: protocol.TranscriptAssistant, Text: msg.Text, TurnMs: entry.TurnMs})
			}
			for _, call := range msg.ToolCalls {
				toolAt[call.ID] = len(items)
				items = append(items, protocol.TranscriptItem{Kind: protocol.TranscriptTool, Name: call.Name, Args: string(call.Arguments)})
			}
		case protocol.RoleTool:
			if i, ok := toolAt[msg.ToolCallID]; ok {
				items[i].Text = msg.Text
				items[i].ToolMs = entry.ToolMs
				delete(toolAt, msg.ToolCallID)
				continue
			}
			items = append(items, protocol.TranscriptItem{Kind: protocol.TranscriptTool, Name: msg.ToolName, Text: msg.Text, ToolMs: entry.ToolMs})
		}
	}
	return items
}
