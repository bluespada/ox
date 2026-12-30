package tui

import (
	"context"
	"time"

	"github.com/bluespada/ranch"

	"github.com/bluespada/ox/internal/tui/commands"
	"github.com/bluespada/ox/internal/tui/components/statusline"
	tuistate "github.com/bluespada/ox/internal/tui/state"
)

const (
	sessionsTimeout = 5 * time.Second
	// sessionsLimit caps the rows one fetch returns; the picker windows the
	// list so a long history stays readable.
	sessionsLimit = 100
)

// openResume shows the picker on the selected tab and fetches its rows,
// filtered by query. The footer shows the picker hints while it is open.
func (a *App) openResume(query string) {
	tab := tuistate.Sessions.Get().Tab
	a.closeCompletions()
	tuistate.Sessions.Update(func(s *tuistate.SessionsState) {
		s.Open = true
		s.Query = query
		s.Items = nil
		s.Loading = true
		s.Error = ""
	})
	a.shell.Sessions.Select(0)
	statusline.SetOverlay(commands.ResumeHints())
	a.fetchSessions(tab, query)
}

// fetchSessions asks the server for the picker rows of tab and fills the
// state. A newer fetch supersedes a pending one, so only the last reply wins.
func (a *App) fetchSessions(tab int, query string) {
	client := a.currentClient()
	sessionID := a.sessionID()
	if client == nil || sessionID == "" {
		tuistate.Sessions.Update(func(s *tuistate.SessionsState) { s.Loading = false })
		return
	}
	seq := a.sessionsSeq.Add(1)
	ranch.Go(func() {
		ctx, cancel := context.WithTimeout(context.Background(), sessionsTimeout)
		defer cancel()
		items, err := client.Sessions(ctx, sessionID, tab, query, sessionsLimit)
		if a.sessionsSeq.Load() != seq {
			return
		}
		tuistate.Sessions.Update(func(s *tuistate.SessionsState) {
			s.Loading = false
			if err != nil {
				s.Items = nil
				s.Error = err.Error()
				return
			}
			s.Error = ""
			s.Items = items
		})
		a.shell.Sessions.Select(0)
	})
}

// switchResumeTab moves the picker to tab and refetches its rows with the
// same query, so a /resume filter survives a scope change.
func (a *App) switchResumeTab(tab int) {
	state := tuistate.Sessions.Get()
	if !state.Open || state.Tab == tab {
		return
	}
	tuistate.Sessions.Update(func(s *tuistate.SessionsState) {
		s.Tab = tab
		s.Items = nil
		s.Loading = true
		s.Error = ""
	})
	a.shell.Sessions.Select(0)
	a.fetchSessions(tab, state.Query)
}

// moveResume shifts the picker cursor by delta, clamped to the rows.
func (a *App) moveResume(delta int) {
	a.shell.Sessions.Move(delta, len(tuistate.Sessions.Get().Items))
}

// closeResume hides the picker and gives the footer back to the status line.
func (a *App) closeResume() {
	a.sessionsSeq.Add(1)
	tuistate.Sessions.Update(func(s *tuistate.SessionsState) {
		s.Open = false
		s.Items = nil
		s.Loading = false
		s.Error = ""
	})
	statusline.ClearOverlay()
}

// resumeSelected opens the selected session in place of the current one:
// the server resumes the stored session, the transcript is replayed, and the
// picker closes.
func (a *App) resumeSelected() {
	state := tuistate.Sessions.Get()
	selected := a.shell.Sessions.Selected()
	if selected < 0 || selected >= len(state.Items) {
		return
	}
	id := state.Items[selected].ID
	a.closeResume()
	ranch.Go(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := a.startAgent(ctx, id, true); err != nil {
			a.Threads.AppendError(err.Error())
		}
	})
}
