package fuzzy

import "testing"

type sampleItem struct {
	id      string
	title   string
	preview string
}

func TestShouldRankByWeightedFuzzyScore(t *testing.T) {
	items := []sampleItem{
		{id: "a", title: "do codereview on the codebase", preview: "hello"},
		{id: "b", title: "fix the parser", preview: "claude opus note"},
		{id: "c", title: "search sessions", preview: "later"},
	}
	got := Rank(items, "srch sesn", func(item sampleItem) []Field {
		return []Field{{Text: item.title, Weight: 3}, {Text: item.preview, Weight: 1}}
	})
	if len(got) != 1 || got[0].id != "c" {
		t.Fatalf("Rank() = %+v, want item c", got)
	}
}

func TestShouldRankHigherWeightedFieldFirst(t *testing.T) {
	items := []sampleItem{
		{id: "preview", title: "other", preview: "parser notes"},
		{id: "title", title: "fix the parser", preview: "other"},
	}
	got := Rank(items, "parser", func(item sampleItem) []Field {
		return []Field{{Text: item.title, Weight: 3}, {Text: item.preview, Weight: 1}}
	})
	if len(got) != 2 || got[0].id != "title" {
		t.Fatalf("Rank() = %+v, want title match first", got)
	}
}

func TestShouldNotMatchAcrossTwoFields(t *testing.T) {
	items := []sampleItem{
		{id: "x", title: "end", preview: "start"},
	}
	got := Rank(items, "dstart", func(item sampleItem) []Field {
		return []Field{{Text: item.title, Weight: 2}, {Text: item.preview, Weight: 1}}
	})
	if len(got) != 0 {
		t.Fatalf("Rank() = %+v, want no cross-field match", got)
	}
}

func TestShouldKeepInputOrderForEmptyQuery(t *testing.T) {
	items := []sampleItem{{id: "a"}, {id: "b"}}
	got := Rank(items, "   ", func(item sampleItem) []Field {
		return []Field{{Text: item.title, Weight: 1}}
	})
	if len(got) != 2 || got[0].id != "a" || got[1].id != "b" {
		t.Fatalf("Rank() = %+v, want input order untouched", got)
	}
}
