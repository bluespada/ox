package sessions

import (
	"slices"
	"sort"
	"strings"
)

// SessionQuery filters the session catalog for the resume picker and /resume.
type SessionQuery struct {
	// Root is the sessions root directory.
	Root string
	// CWD limits results to one workspace when set.
	CWD string
	// Query matches the session ID, CWD, title, or preview, case-insensitively.
	// Empty matches every session.
	Query string
	// Limit caps the rows returned after sorting. Zero returns every match.
	Limit int
}

// Search returns the sessions under q.Root ordered newest first, filtered by
// q.CWD and q.Query.
func Search(q SessionQuery) ([]Summary, error) {
	summaries, err := List(q.Root)
	if err != nil {
		return nil, err
	}
	needle := strings.ToLower(strings.TrimSpace(q.Query))
	out := make([]Summary, 0, len(summaries))
	for i := range summaries {
		summary := &summaries[i]
		if q.CWD != "" && summary.CWD != q.CWD {
			continue
		}
		if needle != "" && !matches(summary, needle) {
			continue
		}
		out = append(out, *summary)
	}
	sort.SliceStable(out, func(i, j int) bool { return newer(out[i].UpdatedAt, out[j].UpdatedAt) })

	if q.Limit > 0 && len(out) > q.Limit {
		out = slices.Clone(out[:q.Limit])
	}
	return out, nil
}

func newer(a, b string) bool {
	at, errA := parseTimestamp(a)
	bt, errB := parseTimestamp(b)
	if errA != nil || errB != nil {
		return a > b
	}
	return at.After(bt)
}

func matches(summary *Summary, needle string) bool {
	for _, field := range []string{summary.ID, summary.CWD, summary.Title, summary.Preview} {
		if strings.Contains(strings.ToLower(field), needle) {
			return true
		}
	}
	return false
}
