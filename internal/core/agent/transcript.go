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
		}
	}
	if turn := s.activeTurn.Load(); turn != nil {
		copied := *turn
		view.Turn = &copied
	}
	return view
}
