package tool

import (
	"strings"
	"testing"

	"github.com/bluespada/ranch/pkg/rentest"
)

func TestShouldEndAClippedToolLineWithAnEllipsis(t *testing.T) {
	colors := testColors()
	el := Render(Input{
		Name: CodemodeName,
		Args: `{"code":"shell('rm a/b/c')\nreturn {}"}`,
		Calls: []Call{{
			Name:       "shell",
			Args:       `{"command":"rm internal/tui/components/messages/tool/preview_test.go"}`,
			Text:       `{"stdout":"","stderr":"","exitCode":0,"running":false}`,
			DurationMs: 12,
		}},
		Expanded: true,
	}, colors)
	h := rentest.Render(t, testHost{el: el}, rentest.Size{Width: 50, Height: 10})
	defer h.Close()
	if !h.WaitText("…") {
		t.Fatalf("screen = %q, want the clipped call line to end with an ellipsis", h.Text())
	}
	if strings.Contains(h.Text(), "preview_test.go") {
		t.Fatalf("screen = %q, want the long argument cut to the row width", h.Text())
	}
}

func TestShouldKeepCallMetaFixedWhenCommandOverflows(t *testing.T) {
	command := "echo " + strings.Repeat("x", 80)
	el := Render(Input{
		Name:     "shell",
		Expanded: true,
		Calls: []Call{{
			Name:       "shell",
			Args:       `{"command":"` + command + `"}`,
			Text:       `{"stdout":"a\nb\nc\nd\ne","stderr":"","exitCode":0,"running":false}`,
			DurationMs: 18,
		}},
	}, testColors())
	h := rentest.Render(t, testHost{el: el}, rentest.Size{Width: 50, Height: 10})
	defer h.Close()
	if !h.WaitText("· 5 lines · 18ms") {
		t.Fatalf("screen = %q, want the call meta kept whole when the command overflows", h.Text())
	}
	if !strings.Contains(h.Text(), "…") {
		t.Fatalf("screen = %q, want the overflowing command ellipsized", h.Text())
	}
	if strings.Contains(h.Text(), strings.Repeat("x", 80)) {
		t.Fatalf("screen = %q, want the long command cut to the row width", h.Text())
	}
}

func TestShouldNotAddAnEllipsisToAFittingToolLine(t *testing.T) {
	colors := testColors()
	el := Render(Input{
		Name: "shell",
		Args: `{"command":"ls"}`,
		Text: `{"stdout":"a","stderr":"","exitCode":0,"running":false}`,
	}, colors)
	h := rentest.Render(t, testHost{el: el}, rentest.Size{Width: 60, Height: 6})
	defer h.Close()
	if !h.WaitText("Shell ls") {
		t.Fatalf("screen = %q, want the call line", h.Text())
	}
	if strings.Contains(h.Text(), "…") {
		t.Fatalf("screen = %q, want no ellipsis when the line fits", h.Text())
	}
}
