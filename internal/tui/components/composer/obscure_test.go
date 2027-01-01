package composer

import (
	"strings"
	"testing"

	"github.com/bluespada/ranch"
	"github.com/bluespada/ranch/pkg/rentest"
)

func TestShouldHideDraftWhenObscure(t *testing.T) {
	c := New()
	c.Obscure = true
	h := rentest.Render(t, cursorApp{composer: c}, rentest.Size{Width: 40, Height: 6})
	defer h.Close()
	c.Replace(0, 0, "sekret-token")
	h.Wait()
	text := h.Text()
	if strings.Contains(text, "sekret-token") {
		t.Fatalf("screen = %q, want token hidden", text)
	}
	if !strings.Contains(text, "************") {
		t.Fatalf("screen = %q, want twelve stars", text)
	}
	if c.Draft() != "sekret-token" {
		t.Fatalf("draft = %q, want real value kept", c.Draft())
	}
}

func TestShouldShowDraftWhenNotObscure(t *testing.T) {
	c := New()
	h := rentest.Render(t, cursorApp{composer: c}, rentest.Size{Width: 40, Height: 6})
	defer h.Close()
	c.Replace(0, 0, "hello")
	h.Wait()
	if !strings.Contains(h.Text(), "hello") {
		t.Fatalf("screen = %q, want plain text", h.Text())
	}
}

func TestShouldTrimPasteWhenObscure(t *testing.T) {
	c := New()
	c.Obscure = true
	if got := c.pasteText(ranch.PasteContext{Text: "  tok-123  "}); got != "tok-123" {
		t.Fatalf("paste = %q, want trimmed tok-123", got)
	}
}

func BenchmarkComposerRender(b *testing.B) {
	c := New()
	c.Replace(0, 0, "hello world")
	for i := 0; i < b.N; i++ {
		_ = c.Draft()
	}
}
