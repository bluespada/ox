package user

import (
	"strings"
	"testing"

	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"
	"github.com/bluespada/ranch/pkg/rentest"
)

type testHost struct {
	el ranch.Element
}

func (h testHost) Render() ranch.Element { return h.el }

func testColors() *uikit.Colors {
	return &uikit.Colors{
		Foreground: ranch.ColorHex("FFFFFF"),
		Accent:     ranch.ColorHex("7AA2F7"),
	}
}

func TestShouldPaintTheUserPromptBehindTheGutterBar(t *testing.T) {
	el := Render("hello", ranch.ColorHex("E5E5E5"), testColors())
	h := rentest.Render(t, testHost{el: el}, rentest.Size{Width: 40, Height: 2})
	defer h.Close()

	if !h.WaitText("┃ hello") {
		t.Fatalf("screen = %q, want the gutter bar before the prompt", h.Text())
	}
}

func TestShouldKeepEveryTypedLineOnItsOwnRow(t *testing.T) {
	el := Render("one\ntwo\n\nfour", ranch.ColorHex("E5E5E5"), testColors())
	h := rentest.Render(t, testHost{el: el}, rentest.Size{Width: 40, Height: 6})
	defer h.Close()
	h.Wait()

	text := h.Text()
	if strings.Count(text, "┃") != 4 {
		t.Fatalf("screen = %q, want the gutter bar on all four typed lines", text)
	}
	for _, want := range []string{"┃ one", "┃ two", "┃ four"} {
		if !strings.Contains(text, want) {
			t.Fatalf("screen = %q, want %q", text, want)
		}
	}
}

func TestShouldHighlightSigilsInTheUserPrompt(t *testing.T) {
	el := Render("use $teach-me and @cmd/ox/main.go!", ranch.ColorHex("E5E5E5"), testColors())
	spansEl := el.(ranch.Box).Children[0].(ranch.Spans)
	line := spansEl.Lines[0]
	accent := ranch.ColorHex("7AA2F7")
	want := []struct {
		text string
		bold bool
	}{
		{"use ", false},
		{"$teach-me", true},
		{" and ", false},
		{"@cmd/ox/main.go", true},
		{"!", false},
	}
	if len(line) != len(want) {
		t.Fatalf("line = %+v, want %d runs", line, len(want))
	}
	for i, span := range line {
		if span.Text != want[i].text || span.Style.Bold != want[i].bold {
			t.Fatalf("span %d = %+v, want %q bold %t", i, span, want[i].text, want[i].bold)
		}
		if want[i].bold && span.Style.Color != accent {
			t.Fatalf("span %d color = %v, want the accent color", i, span.Style.Color)
		}
	}
}
