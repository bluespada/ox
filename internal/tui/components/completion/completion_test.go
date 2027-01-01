package completion

import (
	"reflect"
	"testing"

	"github.com/bluespada/ranch"
)

func TestShouldDetectSigilsAtTheCaret(t *testing.T) {
	cases := []struct {
		draft  string
		cursor ranch.InputCursor
		want   Query
	}{
		{"/mod", ranch.InputCursor{X: 4}, Query{Sigil: SigilCommand, Text: "mod", Start: 0, End: 4}},
		{"hello @al", ranch.InputCursor{X: 9}, Query{Sigil: SigilMention, Text: "al", Start: 6, End: 9}},
		{"run $sk", ranch.InputCursor{X: 7}, Query{Sigil: SigilSkill, Text: "sk", Start: 4, End: 7}},
		{"see #gen", ranch.InputCursor{X: 8}, Query{Sigil: SigilChannel, Text: "gen", Start: 4, End: 8}},
	}
	for _, tc := range cases {
		got, ok := Detect(tc.draft, tc.cursor)
		if !ok || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("Detect(%q, %+v) = %+v, %v; want %+v, true", tc.draft, tc.cursor, got, ok, tc.want)
		}
	}
}

func TestShouldCloseCompletionsOutsideAToken(t *testing.T) {
	cases := []struct {
		draft  string
		cursor ranch.InputCursor
	}{
		{"hello ", ranch.InputCursor{X: 6}},
		{"path /mo", ranch.InputCursor{X: 8}},
		{"a@b", ranch.InputCursor{X: 3}},
		{"@al ce", ranch.InputCursor{X: 6}},
		{"", ranch.InputCursor{X: 0}},
	}
	for _, tc := range cases {
		if got, ok := Detect(tc.draft, tc.cursor); ok {
			t.Errorf("Detect(%q, %+v) = %+v, want closed", tc.draft, tc.cursor, got)
		}
	}
}

func TestShouldDetectSkillSigilAfterTextInTheSameToken(t *testing.T) {
	got, ok := Detect("install$te", ranch.InputCursor{X: 10})
	want := Query{Sigil: SigilSkill, Text: "te", Start: 7, End: 10}
	if !ok || !reflect.DeepEqual(got, want) {
		t.Fatalf("Detect(install$te) = %+v, %v; want %+v, true", got, ok, want)
	}
}

func TestShouldDetectTheTokenBeforeTheCaret(t *testing.T) {
	got, ok := Detect("hello @al world", ranch.InputCursor{X: 9})
	want := Query{Sigil: SigilMention, Text: "al", Start: 6, End: 9}
	if !ok || !reflect.DeepEqual(got, want) {
		t.Fatalf("Detect() = %+v, %v; want %+v, true", got, ok, want)
	}
}

func TestShouldFilterStaticSourceByPrefixIgnoringCase(t *testing.T) {
	source := NewStatic(SigilMention,
		Item{Value: "@Alpine", Detail: "agent"},
		Item{Value: "@bravo", Detail: "agent"},
		Item{Value: "@alpha", Detail: "agent"},
	)
	got := NewRegistry(source).Complete(Query{Sigil: SigilMention, Text: "al"})
	want := []Item{
		{Value: "@alpha", Detail: "agent"},
		{Value: "@Alpine", Detail: "agent"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Complete() = %+v, want %+v", got, want)
	}
}

func TestShouldKeepRankedSourceOrder(t *testing.T) {
	ranked := NewRankedFunc(SigilSkill, func(string) []Item {
		return []Item{{Value: "$zeta"}, {Value: "$alpha"}}
	})
	got := NewRegistry(ranked).Complete(Query{Sigil: SigilSkill, Text: "x"})
	if len(got) != 2 || got[0].Value != "$zeta" || got[1].Value != "$alpha" {
		t.Fatalf("Complete() = %+v, want the ranked source order kept", got)
	}
	plain := NewFunc(SigilSkill, func(string) []Item {
		return []Item{{Value: "$zeta"}, {Value: "$alpha"}}
	})
	got = NewRegistry(plain).Complete(Query{Sigil: SigilSkill, Text: "x"})
	if len(got) != 2 || got[0].Value != "$alpha" {
		t.Fatalf("Complete() = %+v, want an unranked source sorted by value", got)
	}
}

func TestShouldReturnNoCandidatesForMissingOrStubSources(t *testing.T) {
	registry := NewRegistry(NewStatic(SigilSkill, Item{Value: "$commit"}))
	if got := registry.Complete(Query{Sigil: SigilChannel, Text: "gen"}); len(got) != 0 {
		t.Fatalf("Complete(#gen) = %+v, want none", got)
	}
	stub := NewFunc(SigilChannel, nil)
	if got := NewRegistry(stub).Complete(Query{Sigil: SigilChannel, Text: ""}); len(got) != 0 {
		t.Fatalf("stub Complete(#) = %+v, want none", got)
	}
}
func TestShouldSkipTheListWhenOnlyTheQueryOrSelectionChanges(t *testing.T) {
	items := []Item{{Value: "/help"}}
	prev := State{Query: Query{Text: "he"}, Items: items, Selected: 0}
	next := State{Query: Query{Text: "hel"}, Items: items, Selected: 0}
	if !sameItems(prev.Items, next.Items) {
		t.Fatal("sameItems = false, want true when the Items array is unchanged")
	}

	changed := State{Query: Query{Text: "he"}, Items: []Item{{Value: "/model"}}}
	if sameItems(next.Items, changed.Items) {
		t.Fatal("sameItems = true, want false when the Items array was replaced")
	}
}
