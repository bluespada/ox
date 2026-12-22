package complete

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/bluespada/ranch"

	"github.com/bluespada/ox/internal/tui/state"
)

func commands() []state.Completion {
	return []state.Completion{
		{Value: "help", Label: "help", Description: "Show keys"},
		{Value: "model", Label: "model"},
		{Value: "clear", Label: "clear"},
	}
}

func TestShouldSuggestCommandsWhenSlashStartsLine(t *testing.T) {
	match, ok := Detect(Sources{Commands: commands()}, "/he", ranch.InputCursor{X: 3})
	if !ok {
		t.Fatal("Detect returned false, want command match")
	}
	if match.Kind != state.KindCommand || match.Prefix != "he" || match.Start != 0 || match.End != 3 {
		t.Fatalf("match = %+v, want command /he at 0..3", match)
	}
	if len(match.Items) != 1 || match.Items[0].Value != "help" {
		t.Fatalf("items = %+v, want only help", match.Items)
	}
}

func TestShouldIgnoreSlashNotAtLineStart(t *testing.T) {
	if _, ok := Detect(Sources{Commands: commands()}, "a/b", ranch.InputCursor{X: 3}); ok {
		t.Fatal("Detect returned true for a slash mid-line, want false")
	}
}

func TestShouldIgnoreSlashOnLaterLineWithText(t *testing.T) {
	if _, ok := Detect(Sources{Commands: commands()}, "hi\n/he", ranch.InputCursor{X: 3, Y: 1}); !ok {
		t.Fatal("Detect returned false, want a command on a fresh line")
	}
	if _, ok := Detect(Sources{Commands: commands()}, "hi\n x/he", ranch.InputCursor{X: 5, Y: 1}); ok {
		t.Fatal("Detect returned true for a slash after text, want false")
	}
}

func TestShouldSuggestFilesWhenAtPrefixTyped(t *testing.T) {
	sources := Sources{Files: func(query string) []state.Completion {
		if query != "sr" {
			t.Fatalf("query = %q, want sr", query)
		}
		return []state.Completion{{Value: "src/main.go", Label: "@src/main.go"}}
	}}
	match, ok := Detect(sources, "look @sr", ranch.InputCursor{X: 8})
	if !ok {
		t.Fatal("Detect returned false, want file match")
	}
	if match.Kind != state.KindFile || match.Start != 5 || match.End != 8 {
		t.Fatalf("match = %+v, want file token at 5..8", match)
	}
	if len(match.Items) != 1 || match.Items[0].Value != "src/main.go" {
		t.Fatalf("items = %+v, want src/main.go", match.Items)
	}
}

func TestShouldDisableMentionsWhenNoFileLister(t *testing.T) {
	if _, ok := Detect(Sources{}, "@main", ranch.InputCursor{X: 5}); ok {
		t.Fatal("Detect returned true with no file lister, want false")
	}
}

func TestShouldSuggestSkillsWhenDollarPrefixTyped(t *testing.T) {
	sources := Sources{Skills: []state.Completion{
		{Value: "research", Label: "$research"},
		{Value: "teach-me", Label: "$teach-me"},
	}}
	match, ok := Detect(sources, "please $te", ranch.InputCursor{X: 10})
	if !ok {
		t.Fatal("Detect returned false, want skill match")
	}
	if match.Kind != state.KindSkill || len(match.Items) != 1 || match.Items[0].Value != "teach-me" {
		t.Fatalf("match = %+v, want only teach-me", match)
	}
}

func TestShouldReturnFalseWhenPrefixMatchesNothing(t *testing.T) {
	if _, ok := Detect(Sources{Commands: commands()}, "/zzz", ranch.InputCursor{X: 4}); ok {
		t.Fatal("Detect returned true with no matching command, want false")
	}
}

func TestShouldFindTokenUnderCaretWhenCaretIsMidToken(t *testing.T) {
	match, ok := Detect(Sources{Commands: commands()}, "/help there", ranch.InputCursor{X: 3})
	if !ok {
		t.Fatal("Detect returned false, want match for caret inside token")
	}
	if match.Prefix != "he" || match.End != 5 {
		t.Fatalf("match = %+v, want prefix he ending at 5", match)
	}
}

func TestShouldReplaceTokenAndAddSpaceWhenApplied(t *testing.T) {
	draft, caret := Apply("hello /mo", 6, 9, state.KindCommand, "model")
	if draft != "hello /model " {
		t.Fatalf("draft = %q, want hello /model with trailing space", draft)
	}
	if caret.X != 13 || caret.Y != 0 {
		t.Fatalf("caret = %+v, want column 13", caret)
	}
}

func TestShouldKeepCompletingDirectoryWhenAppliedValueEndsInSlash(t *testing.T) {
	draft, caret := Apply("@sr", 0, 3, state.KindFile, "src/")
	if draft != "@src/" {
		t.Fatalf("draft = %q, want @src/ with no space", draft)
	}
	if caret.X != 5 {
		t.Fatalf("caret = %+v, want column 5", caret)
	}
}

func TestShouldKeepSurroundingTextWhenApplied(t *testing.T) {
	draft, _ := Apply("$re read the docs", 0, 3, state.KindSkill, "research")
	if draft != "$research read the docs" {
		t.Fatalf("draft = %q, want $research then the rest", draft)
	}
}

func TestShouldReturnDraftUnchangedWhenOffsetsOutOfRange(t *testing.T) {
	draft, _ := Apply("abc", 0, 9, state.KindCommand, "help")
	if draft != "abc" {
		t.Fatalf("draft = %q, want abc unchanged", draft)
	}
}

func TestShouldListEntriesAndDirectoriesWhenFileListerQueried(t *testing.T) {
	root := t.TempDir()
	for _, dir := range []string{"src", ".git"} {
		if err := os.Mkdir(filepath.Join(root, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, file := range []string{"src/main.go", "readme.md"} {
		if err := os.WriteFile(filepath.Join(root, file), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	lister := FileLister(root)
	if got := lister(""); len(got) != 2 || got[0].Value != "readme.md" || got[1].Value != "src/" {
		t.Fatalf("items = %+v, want readme.md and src/ with hidden .git skipped", got)
	}
	if got := lister("src/"); len(got) != 1 || got[0].Value != "src/main.go" {
		t.Fatalf("items = %+v, want src/main.go under src/", got)
	}
	if got := lister("missing/"); len(got) != 0 {
		t.Fatalf("items = %+v, want none for a missing directory", got)
	}
}
