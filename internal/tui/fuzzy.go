package tui

import (
	"sort"
	"strings"

	"github.com/bluespada/butil"
)

// fuzzyField is one searchable string and its weight in the score. Scoring
// each field on its own keeps a query from matching letters scattered across
// two strings that only exist side by side on screen.
type fuzzyField struct {
	text   string
	weight int
}

// fuzzyScore returns the best weighted match score across fields.
func fuzzyScore(q *butil.FuzzyQuery, fields ...fuzzyField) (int, bool) {
	best, ok := 0, false
	for _, field := range fields {
		if field.text == "" {
			continue
		}
		score, matched := q.ScoreMatch([]byte(field.text))
		if !matched {
			continue
		}
		score *= field.weight
		if !ok || score > best {
			best, ok = score, true
		}
	}
	return best, ok
}

// rankFuzzy keeps the items whose fields fuzzy-match query, ordered by score
// with ties in the input order. An empty query returns items untouched.
func rankFuzzy[T any](items []T, query string, fields func(T) []fuzzyField) []T {
	query = strings.TrimSpace(query)
	if query == "" {
		return items
	}
	q, err := butil.CompileFuzzy(query, true)
	if err != nil {
		return nil
	}
	type ranked struct {
		item  T
		score int
	}
	matches := make([]ranked, 0, len(items))
	for _, item := range items {
		if score, ok := fuzzyScore(q, fields(item)...); ok {
			matches = append(matches, ranked{item: item, score: score})
		}
	}
	sort.SliceStable(matches, func(i, j int) bool { return matches[i].score > matches[j].score })
	out := make([]T, len(matches))
	for i, match := range matches {
		out[i] = match.item
	}
	return out
}
