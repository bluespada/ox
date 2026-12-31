package composer

import (
	"strings"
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

// setDraft loads multiline text directly: rentest cannot encode Shift+Enter
// and plain Enter submits.
func setDraft(composer *Component, h *rentest.Handle, lines ...string) {
	composer.Replace(0, 0, strings.Join(lines, "\n"))
	h.Wait()
}

func TestShouldGrowAccentBarWithInputHeight(t *testing.T) {
	composer := New()
	h := rentest.Render(t, cursorApp{composer: composer}, rentest.Size{Width: 30, Height: 10})
	defer h.Close()

	if got := strings.Count(h.Text(), "┃"); got != 1 {
		t.Fatalf("bars = %d, want 1 for an empty draft\n%s", got, h.Text())
	}
	setDraft(composer, h, "one", "two", "three")
	if got := strings.Count(h.Text(), "┃"); got != 3 {
		t.Fatalf("bars = %d, want 3 after three lines\n%s", got, h.Text())
	}
}

func TestShouldCapComposerRowsFromTerminalHeight(t *testing.T) {
	cases := []struct {
		rows, want int
	}{
		{0, 6},
		{10, 5},
		{20, 6},
		{30, 9},
	}
	for _, c := range cases {
		if got := maxLines(c.rows); got != c.want {
			t.Errorf("maxLines(%d) = %d, want %d", c.rows, got, c.want)
		}
	}

	composer := New()
	h := rentest.Render(t, cursorApp{composer: composer}, rentest.Size{Width: 30, Height: 10})
	defer h.Close()
	setDraft(composer, h, "a", "b", "c", "d", "e", "f", "g")
	if got := strings.Count(h.Text(), "┃"); got != 5 {
		t.Fatalf("bars = %d, want 5 rows on a 10-row terminal\n%s", got, h.Text())
	}
}

// pasteDraft feeds text through the Input PasteHandler the way the engine
// does, then submits and returns what OnSubmit received.
func pasteDraft(t *testing.T, composer *Component, text string) string {
	t.Helper()
	submitted := ""
	composer.OnSubmit = func(s string) { submitted = s }
	h := rentest.Render(t, cursorApp{composer: composer}, rentest.Size{Width: 40, Height: 10})
	defer h.Close()
	got := composer.collapsePaste(text)
	if got == "" {
		t.Fatalf("collapsePaste = %q", got)
	}
	composer.Replace(0, len(composer.Draft()), got)
	h.Wait()
	return submitted
}

func TestShouldInsertASmallPasteAsIs(t *testing.T) {
	composer := New()
	pasteDraft(t, composer, "hello\nworld")
	if got := composer.Draft(); got != "hello\nworld" {
		t.Fatalf("Draft = %q, want the paste as-is", got)
	}
}

func TestShouldCollapseALongPasteAndExpandItOnSubmit(t *testing.T) {
	composer := New()
	submitted := ""
	composer.OnSubmit = func(s string) { submitted = s }
	h := rentest.Render(t, cursorApp{composer: composer}, rentest.Size{Width: 40, Height: 10})
	defer h.Close()

	big := strings.Repeat("x", 1001)
	marker := composer.collapsePaste(big)
	if marker != "[paste #1 1001 chars]" {
		t.Fatalf("marker = %q, want [paste #1 1001 chars]", marker)
	}
	composer.Replace(0, 0, "hi ")
	composer.Replace(len(composer.Draft()), len(composer.Draft()), marker)
	h.Wait()
	if got := composer.Draft(); got != "hi "+marker {
		t.Fatalf("Draft = %q, want the marker inline", got)
	}
	h.Key(ranch.KeyEnter)
	h.Wait()
	if !strings.HasPrefix(submitted, "hi ") || !strings.HasSuffix(submitted, big) {
		t.Fatalf("submitted = %q..., want the full paste expanded", submitted[:min(40, len(submitted))])
	}
	if len(composer.pastes) != 0 {
		t.Fatalf("pastes = %v, want the registry cleared after submit", composer.pastes)
	}
}

func TestShouldCollapseAManyLinePasteByLineCount(t *testing.T) {
	composer := New()
	big := strings.Join(make([]string, 11), "\n")
	marker := composer.collapsePaste(big)
	if marker != "[paste #1 +11 lines]" {
		t.Fatalf("marker = %q, want [paste #1 +11 lines]", marker)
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
