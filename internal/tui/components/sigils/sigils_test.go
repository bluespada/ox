package sigils

import "testing"

func TestShouldFindDollarTokensInALine(t *testing.T) {
	got := Dollar("use $teach-me and $a_b.c, not $ or $")
	want := []Range{{Start: 4, End: 13}, {Start: 18, End: 24}}
	if len(got) != len(want) {
		t.Fatalf("Dollar() = %+v, want %d ranges", got, len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("range %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestShouldFindMentionPathsOnlyAfterWhitespace(t *testing.T) {
	got := Mention("see @cmd/ox/main.go and mail user@example.com, @ or @")
	want := []Range{{Start: 4, End: 19}}
	if len(got) != len(want) || got[0] != want[0] {
		t.Fatalf("Mention() = %+v, want %+v", got, want)
	}
}

func TestShouldReportBothSigilsInOrder(t *testing.T) {
	got := Tokens("@cmd/ox/main.go then $teach-me")
	want := []Range{{Start: 0, End: 15}, {Start: 21, End: 30}}
	if len(got) != len(want) {
		t.Fatalf("Tokens() = %+v, want %d ranges", got, len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("range %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}
