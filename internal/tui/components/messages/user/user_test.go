package user

import (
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
	raw := ranch.Text{Child: "hello"}
	el := Render(raw, ranch.ColorHex("E5E5E5"), testColors())
	h := rentest.Render(t, testHost{el: el}, rentest.Size{Width: 40, Height: 2})
	defer h.Close()

	if !h.WaitText("┃ hello") {
		t.Fatalf("screen = %q, want the gutter bar before the prompt", h.Text())
	}
}

func TestShouldHighlightSigilsInTheUserPrompt(t *testing.T) {
	raw := ranch.Box{Children: []ranch.Element{
		ranch.Spans{Lines: [][]ranch.Span{{{Text: "use $teach-me", Style: ranch.TextStyle{Color: ranch.ColorHex("E5E5E5")}}}}},
	}}
	el := Render(raw, ranch.ColorHex("E5E5E5"), testColors())
	box := el.(ranch.Box)
	inner := box.Children[0].(ranch.Box)
	line := inner.Children[0].(ranch.Spans).Lines[0]
	if len(line) != 2 || line[1].Text != "$teach-me" || line[1].Style.Color != ranch.ColorHex("7AA2F7") {
		t.Fatalf("line = %+v, want the sigil token in accent", line)
	}
}
