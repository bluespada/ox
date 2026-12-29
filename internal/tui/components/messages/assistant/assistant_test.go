package assistant

import (
	"testing"

	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"
	"github.com/bluespada/ranch-ui-kit/components"
	"github.com/bluespada/ranch/pkg/rentest"
)

type testHost struct {
	el ranch.Element
}

func (h testHost) Render() ranch.Element { return h.el }

func testColors() *uikit.Colors {
	return &uikit.Colors{
		Foreground: ranch.ColorHex("FFFFFF"),
		Background: ranch.ColorHex("000000"),
		Accent:     ranch.ColorHex("7AA2F7"),
	}
}

func TestShouldPaintTheAssistantBulletBeforeTheContent(t *testing.T) {
	raw := ranch.Text{Child: "hello"}
	el := Render(raw, ranch.ColorHex("E5E5E5"), testColors(), false)
	h := rentest.Render(t, testHost{el: el}, rentest.Size{Width: 40, Height: 2})
	defer h.Close()

	if !h.WaitText("• hello") {
		t.Fatalf("screen = %q, want the agent bullet before the content", h.Text())
	}
}

func TestShouldAnimateThePrefixWhileStreaming(t *testing.T) {
	raw := ranch.Text{Child: "hello"}
	streaming := Render(raw, ranch.ColorHex("E5E5E5"), testColors(), true).(components.MessageContent)
	if streaming.Finished || streaming.PrefixStyle != components.PrefixShimmerWave {
		t.Fatalf("streaming content = %+v, want an unfinished shimmer prefix", streaming)
	}
	settled := Render(raw, ranch.ColorHex("E5E5E5"), testColors(), false).(components.MessageContent)
	if !settled.Finished {
		t.Fatal("settled content = unfinished, want Finished set")
	}
}

func TestShouldHighlightSigilsInTheAssistantContent(t *testing.T) {
	raw := ranch.Box{Children: []ranch.Element{
		ranch.Spans{Lines: [][]ranch.Span{{{Text: "run $shell now", Style: ranch.TextStyle{Color: ranch.ColorHex("E5E5E5")}}}}},
	}}
	el := Render(raw, ranch.ColorHex("E5E5E5"), testColors(), false).(components.MessageContent)
	line := el.Content.(ranch.Box).Children[0].(ranch.Spans).Lines[0]
	if line[1].Text != "$shell" || line[1].Style.Color != ranch.ColorHex("7AA2F7") {
		t.Fatalf("line = %+v, want the sigil token in accent", line)
	}
}
