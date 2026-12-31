package tool

import (
	"strings"
	"testing"

	"github.com/bluespada/ranch/pkg/rentest"
)

func TestShouldKeepTheHeaderOnOneLineWithTheHintAtTheRightEdge(t *testing.T) {
	command := "echo " + strings.Repeat("x", 80) + " && git push origin main"
	el := Render(Input{Name: "shell", Args: `{"command":"` + command + `"}`}, testColors())
	h := rentest.Render(t, testHost{el: el}, rentest.Size{Width: 60, Height: 4})
	defer h.Close()

	if !h.WaitText("(ctrl+o to expand)") {
		t.Fatalf("screen = %q, want the expand hint", h.Text())
	}
	lines := strings.Split(strings.TrimRight(h.Text(), "\n"), "\n")
	if len(lines) != 1 {
		t.Fatalf("screen = %q, want exactly one header line", h.Text())
	}
	if !strings.HasSuffix(lines[0], "(ctrl+o to expand)") {
		t.Fatalf("line = %q, want the hint at the right edge", lines[0])
	}
	if got := len([]rune(lines[0])); got != 60 {
		t.Fatalf("line width = %d, want 60", got)
	}
}

func TestShouldClipALongGroupHeaderToTheRightAlignedHint(t *testing.T) {
	calls := make([]Call, 0, 4)
	for _, name := range []string{"shell", "read", "edit_patch", "write"} {
		calls = append(calls, Call{Name: name, Args: "{\"path\":\"" + strings.Repeat("p", 40) + "\"}"})
	}
	el := Render(Input{Calls: calls}, testColors())
	h := rentest.Render(t, testHost{el: el}, rentest.Size{Width: 60, Height: 4})
	defer h.Close()

	if !waitText(t, h, "(ctrl+o to expand)") {
		t.Fatalf("screen = %q, want the expand hint on screen", h.Text())
	}
	lines := strings.Split(strings.TrimRight(h.Text(), "\n"), "\n")
	if len(lines) != 1 || len([]rune(lines[0])) != 60 || !strings.HasSuffix(lines[0], "(ctrl+o to expand)") {
		t.Fatalf("screen = %q, want one clipped header line with the hint at the right edge", h.Text())
	}
}

func TestShouldKeepTheFailedSuffixOnTheSingleLineHeader(t *testing.T) {
	el := Render(Input{Name: "shell", Args: "{\"command\":\"false\"}", Failed: true}, testColors())
	h := rentest.Render(t, testHost{el: el}, rentest.Size{Width: 60, Height: 4})
	defer h.Close()

	if !waitText(t, h, "• Shell false failed (ctrl+o to expand)") {
		t.Fatalf("screen = %q, want the failed suffix", h.Text())
	}
	lines := strings.Split(strings.TrimRight(h.Text(), "\n"), "\n")
	if len(lines) != 1 || !strings.HasSuffix(lines[0], "(ctrl+o to expand)") {
		t.Fatalf("screen = %q, want one line with the failed suffix and the hint at the right edge", h.Text())
	}
}
