package app

import (
	"errors"

	"github.com/bluespada/ox/internal/commands"
	"github.com/bluespada/ox/internal/core/agent"
)

// sessionRows lists the sessions matching query, newest first. tab 0 (Current
// workspace) limits the list to the current workspace; any other tab lists
// every workspace.
func (a *App) sessionRows(tab int, query string) []commands.SessionRow {
	rows := a.sessionManager().Rows(tab, query)
	out := make([]commands.SessionRow, 0, len(rows))
	for _, row := range rows {
		out = append(out, commands.SessionRow{
			ID:        row.ID,
			CWD:       row.CWD,
			Preview:   row.Preview,
			UpdatedAt: row.UpdatedAt,
			Entries:   row.Entries,
			Turns:     row.Turns,
			Model:     row.Model,
			Effort:    row.Effort,
		})
	}
	return out
}

// resolveSession turns a /resume argument into one session ID. An exact ID
// wins; otherwise a unique prefix or substring match resolves.
func (a *App) resolveSession(query string) (string, error) {
	id, err := a.sessionManager().Resolve(query)
	if err != nil {
		if errors.Is(err, agent.ErrSessionNotFound) {
			return "", errSessionNotFound
		}
		return "", errSessionAmbiguous
	}
	return id, nil
}
