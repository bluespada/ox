package composer

import (
	"testing"

	"github.com/bluespada/ranch"
	"github.com/bluespada/ranch/pkg/rentest"
)

type cursorApp struct {
	composer *Component
}

func (a cursorApp) Render() ranch.Element { return a.composer.Render() }

func TestShouldInsertAtCursorPositionAfterMovingLeft(t *testing.T) {
	composer := New()
	h := rentest.Render(t, cursorApp{composer: composer}, rentest.Size{Width: 30, Height: 3})
	defer h.Close()

	h.Type("abc")
	h.Key(ranch.KeyLeft)
	h.Key(ranch.KeyLeft)
	h.Type("X")

	if got := composer.store.Get().Draft; got != "aXbc" {
		t.Fatalf("Draft = %q, want aXbc", got)
	}
}

func TestShouldHighlightDollarAndMentionTokens(t *testing.T) {
	color := ranch.ColorHex("7AA2F7")
	spans := highlightSigils("see $teach-me and @cmd/ox/main.go!", color)
	want := []struct {
		text string
		bold bool
	}{
		{"see ", false},
		{"$teach-me", true},
		{" and ", false},
		{"@cmd/ox/main.go", true},
		{"!", false},
	}
	if len(spans) != len(want) {
		t.Fatalf("spans = %+v, want %d runs", spans, len(want))
	}
	for i, span := range spans {
		if span.Text != want[i].text || span.Style.Bold != want[i].bold {
			t.Fatalf("span %d = %+v, want %q bold %t", i, span, want[i].text, want[i].bold)
		}
		if want[i].bold && span.Style.Color != color {
			t.Fatalf("span %d color = %v, want the primary color", i, span.Style.Color)
		}
	}
	if spans := highlightSigils("plain $ and @ no token", color); len(spans) != 1 || spans[0].Style.Bold {
		t.Fatalf("spans = %+v, want a single plain run for bare sigils", spans)
	}
}
