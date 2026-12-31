package tui

import (
	"context"
	"strings"
	"time"

	"github.com/bluespada/ranch"

	"github.com/bluespada/ox/internal/protocol"
	"github.com/bluespada/ox/internal/tui/commands"
	"github.com/bluespada/ox/internal/tui/components/statusline"
	tuistate "github.com/bluespada/ox/internal/tui/state"
	"github.com/bluespada/ox/internal/util/fuzzy"
)

const sessionsTimeout = 5 * time.Second

// openResume shows the picker and fetches every stored session once. The
// scope tab and the query filter the cached list on the client, so switching
// tabs never hits the server again.
func (a *App) openResume(query string) {
	a.closeCompletions()
	tuistate.View.Update(func(s *tuistate.ViewState) { s.PaneOpen = true })
	tuistate.Sessions.Update(func(s *tuistate.SessionsState) {
		s.Open = true
		s.Query = query
		s.Loading = true
		s.Error = ""
		s.Items = filterSessions(s.All, s.Tab, tuistate.UI.Get().CWD, query)
	})
	a.shell.Sessions.Select(0)
	statusline.SetOverlay(commands.ResumeHints())
	a.fetchSessions()
}

// fetchSessions asks the server for every stored session and refills the
// filtered rows from the cache. A newer fetch supersedes a pending one, so
// only the last reply wins.
func (a *App) fetchSessions() {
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
		all, err := client.Sessions(ctx, sessionID)
		if a.sessionsSeq.Load() != seq {
			return
		}
		tuistate.Sessions.Update(func(s *tuistate.SessionsState) {
			s.Loading = false
			if err != nil {
				s.Error = err.Error()
				s.Items = filterSessions(s.All, s.Tab, tuistate.UI.Get().CWD, s.Query)
				return
			}
			s.Error = ""
			s.All = all
			s.Items = filterSessions(s.All, s.Tab, tuistate.UI.Get().CWD, s.Query)
		})
		a.shell.Sessions.Select(0)
	})
}

// switchResumeTab moves the picker to tab and filters the cached rows with
// the same query, so a /resume filter survives a scope change.
func (a *App) switchResumeTab(tab int) {
	state := tuistate.Sessions.Get()
	if !state.Open || state.Tab == tab {
		return
	}
	tuistate.Sessions.Update(func(s *tuistate.SessionsState) {
		s.Tab = tab
		s.Items = filterSessions(s.All, tab, tuistate.UI.Get().CWD, s.Query)
	})
	a.shell.Sessions.Select(0)
}

// filterSessions narrows the cached rows to one scope tab and query. Tab 0
// keeps the sessions of cwd; TabAll keeps every workspace. A non-empty query
// fuzzy-matches title, cwd, ID, and preview, with title ranked first and the
// preview flattened to one line.
func filterSessions(all []protocol.SessionSummary, tab int, cwd, query string) []protocol.SessionSummary {
	scoped := make([]protocol.SessionSummary, 0, len(all))
	for i := range all {
		item := all[i]
		if tab != 1 && cwd != "" && item.CWD != cwd {
			continue
		}
		scoped = append(scoped, item)
	}
	return fuzzy.Rank(scoped, query, func(item protocol.SessionSummary) []fuzzy.Field {
		return []fuzzy.Field{
			{Text: item.Title, Weight: 3},
			{Text: item.CWD, Weight: 2},
			{Text: item.ID, Weight: 1},
			{Text: oneLine(item.Preview), Weight: 1},
		}
	})
}

// oneLine flattens a multiline preview so a fuzzy match cannot run across its
// newlines.
func oneLine(text string) string {
	if i := strings.IndexByte(text, '\n'); i >= 0 {
		text = text[:i]
	}
	return text
}

// moveResume shifts the picker cursor by delta, clamped to the rows.
func (a *App) moveResume(delta int) {
	a.shell.Sessions.Move(delta, len(tuistate.Sessions.Get().Items))
}

// closeResume hides the picker and gives the footer back to the status line.
func (a *App) closeResume() {
	a.sessionsSeq.Add(1)
	tuistate.View.Update(func(s *tuistate.ViewState) {
		if s.PaneOpen {
			s.PaneClosedMs = time.Now().UnixMilli()
		}
		s.PaneOpen = false
	})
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
