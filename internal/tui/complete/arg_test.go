package complete

import (
	"testing"

	"github.com/bluespada/ranch"
)

func argSources() Sources {
	return Sources{
		Commands: commands(),
		Args: func(command, prefix string) []Completion {
			switch command {
			case "model":
				return []Completion{{Value: "acme/fast"}, {Value: "acme/slow"}}
			case "effort":
				return []Completion{{Value: "low"}, {Value: "high"}}
			}
			return nil
		},
	}
}

func TestShouldSuggestArgumentValuesWhenSlashCommandAndSpaceTyped(t *testing.T) {
	match, ok := Detect(argSources(), "/model ac", ranch.InputCursor{X: 9})
	if !ok {
		t.Fatal("Detect returned false, want argument match")
	}
	if match.Kind != KindArg || match.Start != 7 || match.End != 9 || match.Prefix != "ac" {
		t.Fatalf("match = %+v, want argument token ac at 7..9", match)
	}
	if len(match.Items) != 2 || match.Items[0].Value != "acme/fast" {
		t.Fatalf("items = %+v, want the two model refs", match.Items)
	}
}

func TestShouldSuggestEveryArgumentWhenSpaceTypedAlone(t *testing.T) {
	match, ok := Detect(argSources(), "/effort ", ranch.InputCursor{X: 8})
	if !ok {
		t.Fatal("Detect returned false, want the empty argument matched")
	}
	if match.Kind != KindArg || match.Start != 8 || match.End != 8 || len(match.Items) != 2 {
		t.Fatalf("match = %+v, want two effort values at 8..8", match)
	}
}

func TestShouldIgnoreArgumentWhenCommandUnknown(t *testing.T) {
	if _, ok := Detect(argSources(), "/bogus v", ranch.InputCursor{X: 8}); ok {
		t.Fatal("Detect returned true for an unknown command argument, want false")
	}
}

func TestShouldIgnoreArgumentWhenNoArgumentSource(t *testing.T) {
	if _, ok := Detect(Sources{Commands: commands()}, "/model a", ranch.InputCursor{X: 8}); ok {
		t.Fatal("Detect returned true with no Args source, want false")
	}
}

func TestShouldIgnoreArgumentWhenItIsTheSecondArgument(t *testing.T) {
	if _, ok := Detect(argSources(), "/model acme/fast extra", ranch.InputCursor{X: 21}); ok {
		t.Fatal("Detect returned true for a second argument, want false")
	}
}

func TestShouldIgnoreArgumentWhenLineHasLeadingText(t *testing.T) {
	if _, ok := Detect(argSources(), "hi /model ac", ranch.InputCursor{X: 12}); ok {
		t.Fatal("Detect returned true for an argument whose command is not at line start, want false")
	}
}

func TestShouldApplyArgumentBareWhenTokenIsAnArgument(t *testing.T) {
	draft, caret := Apply("/model ac", 7, 9, KindArg, "acme/fast")
	if draft != "/model acme/fast " {
		t.Fatalf("draft = %q, want /model acme/fast with a trailing space", draft)
	}
	if caret.X != 17 || caret.Y != 0 {
		t.Fatalf("caret = %+v, want column 17", caret)
	}
}
