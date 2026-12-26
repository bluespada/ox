package transcript

import (
	"strings"
	"testing"
)

func TestShouldFormatSubThousandTokenCountWithoutSeparator(t *testing.T) {
	if got := tokenCount(999); got != "999" {
		t.Fatalf("tokenCount(999) = %q, want 999", got)
	}
}

func TestShouldFormatThousandTokenCountWithSeparator(t *testing.T) {
	if got := tokenCount(1000); got != "1,000" {
		t.Fatalf("tokenCount(1000) = %q, want 1,000", got)
	}
}

func TestShouldFormatMillionTokenCountWithTwoSeparators(t *testing.T) {
	if got := tokenCount(1000000); got != "1,000,000" {
		t.Fatalf("tokenCount(1000000) = %q, want 1,000,000", got)
	}
}

func TestShouldSummarizeEmptyArgsAsEmpty(t *testing.T) {
	if got := argsSummary(""); got != "" {
		t.Fatalf("argsSummary(empty) = %q, want empty", got)
	}
}

func TestShouldSummarizeJSONCommandArg(t *testing.T) {
	if got := argsSummary(`{"command":"ls -la"}`); got != "ls -la" {
		t.Fatalf("argsSummary = %q, want ls -la", got)
	}
}

func TestShouldSummarizeJSONQueryArg(t *testing.T) {
	if got := argsSummary(`{"query":"foo"}`); got != "foo" {
		t.Fatalf("argsSummary = %q, want foo", got)
	}
}

func TestShouldSummarizeJSONPathArg(t *testing.T) {
	if got := argsSummary(`{"path":"/tmp/a"}`); got != "/tmp/a" {
		t.Fatalf("argsSummary = %q, want /tmp/a", got)
	}
}

func TestShouldHideCodeAndStatusOnlyArg(t *testing.T) {
	if got := argsSummary(`{"code":"x","status":"ok"}`); got != "" {
		t.Fatalf("argsSummary = %q, want empty for a codemode call", got)
	}
}

func TestShouldPreferCommandOverCodeArg(t *testing.T) {
	if got := argsSummary(`{"code":"x","command":"ls"}`); got != "ls" {
		t.Fatalf("argsSummary = %q, want ls", got)
	}
}

func TestShouldFlattenNonJSONArgsToOneLine(t *testing.T) {
	if got := argsSummary("  two   words  here "); got != "two words here" {
		t.Fatalf("argsSummary = %q, want one space between words", got)
	}
}

func TestShouldTruncateLongArgToMaxArgRunes(t *testing.T) {
	long := strings.Repeat("a", 70)
	got := argsSummary(long)
	want := strings.Repeat("a", maxArgRunes-1) + "…"
	if got != want {
		t.Fatalf("argsSummary(long) = %q, want %q", got, want)
	}
}

func TestShouldKeepEmptyResultEmpty(t *testing.T) {
	if got := shorten(""); got != "" {
		t.Fatalf("shorten(empty) = %q, want empty", got)
	}
}

func TestShouldKeepShortResult(t *testing.T) {
	if got := shorten("one\ntwo"); got != "one\ntwo" {
		t.Fatalf("shorten = %q, want one\\ntwo", got)
	}
}

func TestShouldHideResultLinesPastMaxResultLines(t *testing.T) {
	got := shorten("1\n2\n3\n4\n5\n6")
	want := "1\n2\n3\n4\n… +2 lines"
	if got != want {
		t.Fatalf("shorten = %q, want %q", got, want)
	}
}

func TestShouldTruncateLongResultLine(t *testing.T) {
	long := strings.Repeat("b", 200)
	got := shorten(long)
	want := strings.Repeat("b", maxResultRunes-1) + "…"
	if got != want {
		t.Fatalf("shorten(long) = %q, want %q", got, want)
	}
}
