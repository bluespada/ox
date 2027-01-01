package composer

import (
	"strings"
	"testing"

	"github.com/bluespada/ranch"

	"github.com/bluespada/ranch/pkg/rentest"
)

// A pasted or dropped file list inserts its paths, one per line, whether one
// file or many, and never collapses to a marker.
func TestShouldInsertPastedFilePathsOnePerLine(t *testing.T) {
	c := New()
	got := c.pasteText(ranch.PasteContext{
		Text: "/tmp/a.png\n/tmp/b.png",
		Files: []ranch.PasteFile{
			{Path: "/tmp/a.png", MIME: "image/png"},
			{Path: "/tmp/b.png", MIME: "image/png"},
		},
	})
	if got != "/tmp/a.png\n/tmp/b.png" {
		t.Fatalf("pasteText = %q, want the two paths one per line", got)
	}
}

func TestShouldNotCollapseAManyFilePaste(t *testing.T) {
	c := New()
	files := make([]ranch.PasteFile, 0, 12)
	paths := make([]string, 0, 12)
	for i := range 12 {
		path := "/tmp/file" + string(rune('a'+i)) + ".png"
		files = append(files, ranch.PasteFile{Path: path, MIME: "image/png"})
		paths = append(paths, path)
	}
	got := c.pasteText(ranch.PasteContext{Text: strings.Join(paths, "\n"), Files: files})
	if got != strings.Join(paths, "\n") {
		t.Fatalf("pasteText = %q, want every path inline", got)
	}
	if len(c.pastes) != 0 {
		t.Fatalf("pastes = %v, want no collapse marker for a file paste", c.pastes)
	}
}

func TestShouldKeepTextPasteBehaviourWhenNoFiles(t *testing.T) {
	c := New()
	if got := c.pasteText(ranch.PasteContext{Text: "hello\nworld"}); got != "hello\nworld" {
		t.Fatalf("pasteText = %q, want the text as-is", got)
	}
	big := strings.Repeat("x", largePasteRunes+1)
	if got := c.pasteText(ranch.PasteContext{Text: big}); !strings.HasPrefix(got, "[paste #1") {
		t.Fatalf("pasteText = %q, want the large text paste collapsed", got)
	}
}

func TestShouldInsertAtTheCaret(t *testing.T) {
	c := New()
	h := rentest.Render(t, cursorApp{composer: c}, rentest.Size{Width: 40, Height: 6})
	defer h.Close()
	c.Replace(0, 0, "hello world")
	h.Wait()
	h.Key(ranch.KeyLeft)
	h.Key(ranch.KeyLeft)
	h.Key(ranch.KeyLeft)
	h.Key(ranch.KeyLeft)
	h.Key(ranch.KeyLeft)
	c.Insert("big ")
	h.Wait()
	if got := c.Draft(); got != "hello big world" {
		t.Fatalf("Draft = %q, want the path inserted at the caret", got)
	}
}
