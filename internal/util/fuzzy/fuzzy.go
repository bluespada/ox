// Package fuzzy ranks items against a case-insensitive fuzzy query using
// per-field weights so matches cannot span unrelated fields.
package fuzzy

import (
	"sort"
	"strings"

	"github.com/bluespada/butil"
)

// Field is one searchable string and its weight in the score. Scoring each
// field on its own keeps a query from matching letters scattered across two
// strings that only exist side by side on screen.
type Field struct {
	Text   string
	Weight int
}

// Score returns the best weighted match score across fields.
func Score(q *butil.FuzzyQuery, fields ...Field) (int, bool) {
	best, ok := 0, false
	for _, field := range fields {
		if field.Text == "" {
			continue
		}
		score, matched := q.ScoreMatch([]byte(field.Text))
		if !matched {
			continue
		}
		score *= field.Weight
		if !ok || score > best {
			best, ok = score, true
		}
	}
	return best, ok
}

// Rank keeps the items whose fields fuzzy-match query, ordered by score with
// ties in the input order. An empty query returns items untouched.
func Rank[T any](items []T, query string, fields func(T) []Field) []T {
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
		if score, ok := Score(q, fields(item)...); ok {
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
