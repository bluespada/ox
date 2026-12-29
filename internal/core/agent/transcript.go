package agent

import (
	"github.com/bluespada/ox/internal/core/sessions"
	"github.com/bluespada/ox/internal/protocol"
)

// Transcript returns the active session's stored turns as replay rows for a
// client attaching to the agent, plus the running turn's status when one is in
// progress. Committed entries come first, followed by the staged messages of a
// turn still in progress, so a resume during a tool call replays the rows
// buffered until CommitTurn and restores the indicator the missed events built.
func (s *Service) Transcript() protocol.TranscriptView {
	var view protocol.TranscriptView
	if s.opts.Sessions != nil {
		if store := s.opts.Sessions.Active(); store != nil {
			view.Items = transcriptRows(store.ActiveLiveEntries())
		}
	}
	if turn := s.activeTurn.Load(); turn != nil {
		copied := *turn
		view.Turn = &copied
	}
	return view
}

// transcriptRows projects stored entries into render rows: user prompts,
// assistant text, and tool calls whose result replaces the arguments.
func transcriptRows(entries []sessions.Entry) []protocol.TranscriptItem {
	items := make([]protocol.TranscriptItem, 0, len(entries))
	toolAt := map[string]int{}
	for i := range entries {
		entry := &entries[i]
		if entry.Type == sessions.KindNotice {
			items = append(items, protocol.TranscriptItem{Kind: protocol.TranscriptNotice, Level: entry.Level, Text: entry.Text})
			continue
		}
		if entry.Compaction != nil {
			items = append(items, protocol.TranscriptItem{Kind: protocol.TranscriptCompaction, Text: entry.Compaction.Summary, TokensBefore: int64(entry.Compaction.TokensBefore)})
			continue
		}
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
