package bm25

import (
	"errors"
	"math"
	"reflect"
	"testing"
)

const epsilon = 1e-12

func corpus() []Document {
	return []Document{
		{ID: "d0", Text: "cat cat dog"},
		{ID: "d1", Text: "cat bird"},
		{ID: "d2", Text: "dog bird fish"},
	}
}

func mustIndex(t *testing.T, docs []Document, opts Options) *Index {
	t.Helper()
	idx, err := New(docs, opts)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	return idx
}

func assertScore(t *testing.T, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > epsilon {
		t.Fatalf("score = %.15f, want %.15f", got, want)
	}
}

func assertInvalidOptions(t *testing.T, opts Options) {
	t.Helper()
	idx, err := New(corpus(), opts)
	if !errors.Is(err, ErrInvalidOptions) {
		t.Fatalf("New(%+v) error = %v, want ErrInvalidOptions", opts, err)
	}
	if idx != nil {
		t.Fatalf("New(%+v) index = %v, want nil", opts, idx)
	}
}

func TestTokenize(t *testing.T) {
	t.Run("should_fold_case_and_split_on_punctuation", func(t *testing.T) {
		got := Tokenize("Hello, WORLD! foo_bar 42 x _")
		want := []string{"hello", "world", "foo_bar", "42"}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("Tokenize() = %#v, want %#v", got, want)
		}
	})

	t.Run("should_keep_unicode_word_runs_when_letters_are_non_ascii", func(t *testing.T) {
		got := Tokenize("CAFÉ Straße 東京")
		want := []string{"café", "straße", "東京"}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("Tokenize() = %#v, want %#v", got, want)
		}
	})

	t.Run("should_return_nil_when_no_token_has_two_word_chars", func(t *testing.T) {
		got := Tokenize("a b _ !!!")
		if got != nil {
			t.Fatalf("Tokenize() = %#v, want nil", got)
		}
	})
}

func TestNew(t *testing.T) {
	t.Run("should_use_default_options_when_fields_are_zero", func(t *testing.T) {
		zero := mustIndex(t, corpus(), Options{})
		explicit := mustIndex(t, corpus(), DefaultOptions())

		gotZero := zero.Search("cat dog", 3)
		gotExplicit := explicit.Search("cat dog", 3)
		if !reflect.DeepEqual(gotZero, gotExplicit) {
			t.Fatalf("zero options results = %+v, want explicit %+v", gotZero, gotExplicit)
		}
	})

	t.Run("should_return_len_of_indexed_documents", func(t *testing.T) {
		idx := mustIndex(t, corpus(), DefaultOptions())

		if got := idx.Len(); got != 3 {
			t.Fatalf("Len() = %d, want 3", got)
		}
	})

	t.Run("should_reject_invalid_options", func(t *testing.T) {
		assertInvalidOptions(t, Options{K1: -1})
		assertInvalidOptions(t, Options{K1: math.NaN()})
		assertInvalidOptions(t, Options{K1: math.Inf(1)})
		assertInvalidOptions(t, Options{B: -0.1})
		assertInvalidOptions(t, Options{B: 1.1})
		assertInvalidOptions(t, Options{B: math.NaN()})
		assertInvalidOptions(t, Options{B: math.Inf(-1)})
	})

	t.Run("should_keep_indexed_ids_when_input_documents_are_mutated", func(t *testing.T) {
		docs := corpus()
		idx := mustIndex(t, docs, DefaultOptions())
		docs[0].ID = "changed"
		docs[0].Text = "changed"

		got := idx.Search("cat", 1)
		if len(got) != 1 || got[0].ID != "d0" {
			t.Fatalf("Search() = %+v, want d0", got)
		}
	})
}

func TestSearch(t *testing.T) {
	t.Run("should_rank_matching_documents_by_eager_bm25_score", func(t *testing.T) {
		idx := mustIndex(t, corpus(), DefaultOptions())

		got := idx.Search("cat dog", 3)
		want := []Result{
			{ID: "d0", Score: 1.0714452953493812},
			{ID: "d1", Score: 0.5235483465015789},
			{ID: "d2", Score: 0.4471385878229701},
		}
		if len(got) != len(want) {
			t.Fatalf("results = %+v, want %+v", got, want)
		}
		if got[0].ID != "d0" || got[1].ID != "d1" || got[2].ID != "d2" {
			t.Fatalf("ids = %q/%q/%q, want d0/d1/d2", got[0].ID, got[1].ID, got[2].ID)
		}
		assertScore(t, got[0].Score, want[0].Score)
		assertScore(t, got[1].Score, want[1].Score)
		assertScore(t, got[2].Score, want[2].Score)
	})

	t.Run("should_return_only_matching_documents_when_topk_is_larger", func(t *testing.T) {
		idx := mustIndex(t, corpus(), DefaultOptions())

		got := idx.Search("fish", 10)
		if len(got) != 1 || got[0].ID != "d2" {
			t.Fatalf("results = %+v, want only d2", got)
		}
		assertScore(t, got[0].Score, 0.9331132352976423)
	})

	t.Run("should_limit_results_to_topk_when_topk_is_small", func(t *testing.T) {
		idx := mustIndex(t, corpus(), DefaultOptions())

		got := idx.Search("cat dog", 1)
		if len(got) != 1 || got[0].ID != "d0" {
			t.Fatalf("results = %+v, want only d0", got)
		}
	})

	t.Run("should_sum_duplicate_query_terms_as_separate_terms", func(t *testing.T) {
		idx := mustIndex(t, corpus(), DefaultOptions())

		got := idx.Search("cat cat", 2)
		if len(got) != 2 || got[0].ID != "d0" || got[1].ID != "d1" {
			t.Fatalf("results = %+v, want d0 then d1", got)
		}
		assertScore(t, got[0].Score, 1.2486134150528223)
		assertScore(t, got[1].Score, 1.0470966930031578)
	})

	t.Run("should_break_score_ties_by_document_order", func(t *testing.T) {
		docs := []Document{{ID: "a", Text: "cat"}, {ID: "b", Text: "cat"}}
		idx := mustIndex(t, docs, DefaultOptions())

		got := idx.Search("cat", 2)
		if len(got) != 2 || got[0].ID != "a" || got[1].ID != "b" {
			t.Fatalf("results = %+v, want a then b", got)
		}
		assertScore(t, got[0].Score, 0.1823215567939546)
		assertScore(t, got[1].Score, 0.1823215567939546)
	})

	t.Run("should_return_nil_when_query_is_empty_unknown_or_topk_nonpositive", func(t *testing.T) {
		idx := mustIndex(t, corpus(), DefaultOptions())

		if got := idx.Search("", 3); got != nil {
			t.Fatalf("Search(empty) = %+v, want nil", got)
		}
		if got := idx.Search("a", 3); got != nil {
			t.Fatalf("Search(short) = %+v, want nil", got)
		}
		if got := idx.Search("missing", 3); got != nil {
			t.Fatalf("Search(unknown) = %+v, want nil", got)
		}
		if got := idx.Search("cat", 0); got != nil {
			t.Fatalf("Search(topk=0) = %+v, want nil", got)
		}
		if got := idx.Search("cat", -1); got != nil {
			t.Fatalf("Search(topk=-1) = %+v, want nil", got)
		}
	})

	t.Run("should_return_nil_when_index_is_nil", func(t *testing.T) {
		var idx *Index

		if got := idx.Search("cat", 3); got != nil {
			t.Fatalf("Search() = %+v, want nil", got)
		}
	})

	t.Run("should_apply_custom_k1_and_b_when_scoring", func(t *testing.T) {
		idx := mustIndex(t, corpus(), Options{K1: 2, B: 0.5})

		got := idx.Search("cat dog", 3)
		if len(got) != 3 || got[0].ID != "d0" || got[1].ID != "d1" || got[2].ID != "d2" {
			t.Fatalf("results = %+v, want d0/d1/d2", got)
		}
		assertScore(t, got[0].Score, 1.134845126615158)
		assertScore(t, got[1].Score, 0.5127312319044388)
		assertScore(t, got[2].Score, 0.4512034840759062)
	})
}

func TestRerank(t *testing.T) {
	t.Run("should_match_search_scores_when_reranking_indexed_candidates", func(t *testing.T) {
		idx := mustIndex(t, corpus(), DefaultOptions())
		candidates := []Document{
			{ID: "d0", Text: "cat cat dog"},
			{ID: "d1", Text: "cat bird"},
			{ID: "d2", Text: "dog bird fish"},
		}

		got := idx.Rerank("cat dog", candidates, 3)
		want := idx.Search("cat dog", 3)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("Rerank() = %+v, want %+v", got, want)
		}
	})

	t.Run("should_score_new_candidates_against_index_statistics", func(t *testing.T) {
		idx := mustIndex(t, corpus(), DefaultOptions())
		candidates := []Document{{ID: "fresh", Text: "cat cat fish"}}

		got := idx.Rerank("cat dog", candidates, 1)
		if len(got) != 1 || got[0].ID != "fresh" {
			t.Fatalf("Rerank() = %+v, want fresh", got)
		}
		assertScore(t, got[0].Score, 0.6243067075264112)
	})

	t.Run("should_score_unseen_terms_using_zero_document_frequency", func(t *testing.T) {
		idx := mustIndex(t, corpus(), DefaultOptions())
		candidates := []Document{{ID: "fresh", Text: "zebra zebra"}}

		got := idx.Rerank("zebra", candidates, 1)
		if len(got) != 1 {
			t.Fatalf("Rerank() = %+v, want one result", got)
		}
		assertScore(t, got[0].Score, 3.0754765658458076)
	})

	t.Run("should_break_score_ties_by_candidate_order", func(t *testing.T) {
		idx := mustIndex(t, corpus(), DefaultOptions())
		candidates := []Document{{ID: "b", Text: "cat cat dog"}, {ID: "a", Text: "cat cat dog"}}

		got := idx.Rerank("cat dog", candidates, 2)
		if len(got) != 2 || got[0].ID != "b" || got[1].ID != "a" {
			t.Fatalf("Rerank() = %+v, want b then a", got)
		}
	})

	t.Run("should_limit_results_to_topk_when_reranking", func(t *testing.T) {
		idx := mustIndex(t, corpus(), DefaultOptions())
		candidates := []Document{
			{ID: "d0", Text: "cat cat dog"},
			{ID: "d1", Text: "cat bird"},
		}

		got := idx.Rerank("cat dog", candidates, 1)
		if len(got) != 1 || got[0].ID != "d0" {
			t.Fatalf("Rerank() = %+v, want only d0", got)
		}
	})

	t.Run("should_return_nil_when_rerank_inputs_are_empty", func(t *testing.T) {
		idx := mustIndex(t, corpus(), DefaultOptions())
		var nilIndex *Index

		if got := idx.Rerank("", corpus(), 3); got != nil {
			t.Fatalf("Rerank(empty query) = %+v, want nil", got)
		}
		if got := idx.Rerank("cat", nil, 3); got != nil {
			t.Fatalf("Rerank(no candidates) = %+v, want nil", got)
		}
		if got := idx.Rerank("cat", corpus(), 0); got != nil {
			t.Fatalf("Rerank(topk=0) = %+v, want nil", got)
		}
		if got := idx.Rerank("cat", corpus(), -1); got != nil {
			t.Fatalf("Rerank(topk=-1) = %+v, want nil", got)
		}
		if got := nilIndex.Rerank("cat", corpus(), 3); got != nil {
			t.Fatalf("nil.Rerank() = %+v, want nil", got)
		}
	})

	t.Run("should_not_change_index_when_reranking", func(t *testing.T) {
		idx := mustIndex(t, corpus(), DefaultOptions())
		before := idx.Search("cat dog", 3)
		_ = idx.Rerank("zebra", []Document{{ID: "fresh", Text: "zebra zebra"}}, 1)
		after := idx.Search("cat dog", 3)

		if !reflect.DeepEqual(after, before) {
			t.Fatalf("Search() after Rerank = %+v, want %+v", after, before)
		}
	})
}
