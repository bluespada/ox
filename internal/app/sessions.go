package app

import (
	"errors"
	"strings"

	"github.com/bluespada/ox/internal/commands"
	"github.com/bluespada/ox/internal/core/sessions"
)

var (
	// errSessionNotFound reports a /resume argument that matched no session.
	errSessionNotFound = errors.New("no session matched")
	// errSessionAmbiguous reports a /resume query matching more than one.
	errSessionAmbiguous = errors.New("more than one session matched")
)

func (a *App) sessionsRootDir() string {
	if a.sessionsRoot != "" {
		return a.sessionsRoot
	}
	root, err := sessions.DefaultRoot()
	if err != nil {
		return ""
	}
	return root
}

// sessionRows lists the sessions matching query, newest first. tab 0 (Current
// workspace) limits the list to the current workspace; any other tab lists
// every workspace.
func (a *App) sessionRows(tab int, query string) []commands.SessionRow {
	q := sessions.SessionQuery{Root: a.sessionsRootDir(), Query: query}
	if tab == 0 {
		q.CWD = a.cwd
	}
	summaries, err := sessions.Search(q)
	if err != nil {
		return nil
	}
	rows := make([]commands.SessionRow, 0, len(summaries))
	for _, summary := range summaries {
		rows = append(rows, commands.SessionRow{
			ID:        summary.ID,
			CWD:       summary.CWD,
			Preview:   summary.Preview,
			UpdatedAt: summary.UpdatedAt,
			Entries:   summary.Entries,
			Turns:     summary.Turns,
			Model:     summary.Model,
			Effort:    summary.Effort,
		})
	}
	return rows
}

// resolveSession turns a /resume argument into one session ID. An exact ID
// wins; otherwise a unique prefix or substring match resolves.
func (a *App) resolveSession(query string) (string, error) {
	rows := a.sessionRows(1, query)
	if len(rows) == 0 {
		return "", errSessionNotFound
	}
	for _, row := range rows {
		if row.ID == query {
			return row.ID, nil
		}
	}
	var prefix []commands.SessionRow
	for _, row := range rows {
		if strings.HasPrefix(row.ID, query) {
			prefix = append(prefix, row)
		}
	}
	switch {
	case len(prefix) == 1:
		return prefix[0].ID, nil
	case len(prefix) > 1:
		return "", errSessionAmbiguous
	case len(rows) == 1:
		return rows[0].ID, nil
	}
	return "", errSessionAmbiguous
}
