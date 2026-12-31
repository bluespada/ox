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
			view.Items = sessions.TranscriptRows(store.ActiveLiveEntries())
			if partial := store.Partial(); partial != "" {
				view.Items = append(view.Items, protocol.TranscriptItem{Kind: protocol.TranscriptAssistant, Text: partial})
			}
			view.Usage = usageState(store, int(s.contextWindow.Load()))
		}
	}
	if turn := s.activeTurn.Load(); turn != nil {
		copied := *turn
		view.Turn = &copied
		view.Usage.Turn = protocol.Usage{Input: copied.Input, Output: copied.Output}
	}
	if reason, startedMs, ok := s.CompactionStatus(); ok {
		view.Compaction = &protocol.CompactionStatus{Reason: reason, StartedMs: startedMs}
	}
	view.Queue = s.Pending()
	return view
}

// usageState projects a session store into the status-line snapshot: the
// persisted session totals, the active context size, and the turn count.
func usageState(store *sessions.Store, contextWindow int) protocol.UsageState {
	totals := store.UsageTotals()
	return protocol.UsageState{
		Session:       totals.Session,
		ContextUsed:   totals.ContextUsed,
		ContextWindow: contextWindow,
		Turns:         totals.Turns,
		CWD:           store.CWD(),
	}
}
