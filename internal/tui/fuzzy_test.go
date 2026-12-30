package tui

import (
	"testing"

	"github.com/bluespada/ox/internal/protocol"
)

func TestShouldRankSessionsByFuzzyScore(t *testing.T) {
	all := []protocol.SessionSummary{
		{ID: "a", CWD: "/work/here", Title: "do codereview on the codebase", Preview: "hello"},
		{ID: "b", CWD: "/work/here", Title: "fix the parser", Preview: "claude opus note"},
		{ID: "c", CWD: "/work/here", Title: "search sessions", Preview: "later"},
	}
	got := filterSessions(all, 0, "/work/here", "srch sesn")
	if len(got) != 1 || got[0].ID != "c" {
		t.Fatalf("filterSessions() = %+v, want the fuzzy match of search sessions", got)
	}
}

func TestShouldRankTitleMatchesAbovePreviewMatches(t *testing.T) {
	all := []protocol.SessionSummary{
		{ID: "preview", CWD: "/w", Title: "other", Preview: "parser notes"},
		{ID: "title", CWD: "/w", Title: "fix the parser", Preview: "other"},
	}
	got := filterSessions(all, 0, "/w", "parser")
	if len(got) != 2 || got[0].ID != "title" {
		t.Fatalf("filterSessions() = %+v, want the title match first", got)
	}
}

func TestShouldNotMatchAcrossTwoFields(t *testing.T) {
	all := []protocol.SessionSummary{
		{ID: "x", CWD: "/tmp/x", Title: "end", Preview: "start"},
	}
	if got := filterSessions(all, 0, "", "dstart"); len(got) != 0 {
		t.Fatalf("filterSessions() = %+v, want no cross-field match", got)
	}
}

func TestShouldKeepInputOrderForAnEmptyQuery(t *testing.T) {
	all := []protocol.SessionSummary{{ID: "a"}, {ID: "b"}}
	got := filterSessions(all, 0, "", "   ")
	if len(got) != 2 || got[0].ID != "a" {
		t.Fatalf("filterSessions() = %+v, want the input order untouched", got)
	}
}
