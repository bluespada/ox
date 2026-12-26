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
