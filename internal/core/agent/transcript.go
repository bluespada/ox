package agent

import (
	"github.com/bluespada/ox/internal/core/sessions"
	"github.com/bluespada/ox/internal/protocol"
)

// Transcript returns the active session's stored turns as replay rows for a
// client attaching to the agent. Committed entries come first, followed by the
// staged messages of a turn still in progress, so a resume during a tool call
// replays the rows buffered until CommitTurn.
func (s *Service) Transcript() []protocol.TranscriptItem {
	if s.opts.Sessions == nil {
		return nil
	}
	store := s.opts.Sessions.Active()
	if store == nil {
		return nil
	}
	return transcriptRows(store.LiveEntries())
}

// transcriptRows projects stored entries into render rows: user prompts,
// assistant text, and tool calls whose result replaces the arguments.
func transcriptRows(entries []sessions.Entry) []protocol.TranscriptItem {
	items := make([]protocol.TranscriptItem, 0, len(entries))
	toolAt := map[string]int{}
	for _, entry := range entries {
		if entry.Type != sessions.KindMessage || entry.Message == nil {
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
				items = append(items, protocol.TranscriptItem{Kind: protocol.TranscriptReasoning, Text: msg.Reasoning})
			}
			if msg.Text != "" {
				items = append(items, protocol.TranscriptItem{Kind: protocol.TranscriptAssistant, Text: msg.Text})
			}
			for _, call := range msg.ToolCalls {
				toolAt[call.ID] = len(items)
				items = append(items, protocol.TranscriptItem{Kind: protocol.TranscriptTool, Name: call.Name, Text: string(call.Arguments)})
			}
		case protocol.RoleTool:
			if i, ok := toolAt[msg.ToolCallID]; ok {
				items[i].Text = msg.Text
				delete(toolAt, msg.ToolCallID)
				continue
			}
			items = append(items, protocol.TranscriptItem{Kind: protocol.TranscriptTool, Name: msg.ToolName, Text: msg.Text})
		}
	}
	return items
}
