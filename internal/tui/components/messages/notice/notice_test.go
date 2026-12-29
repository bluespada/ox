package notice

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
		Muted:      ranch.ColorHex("808080"),
		Dim:        ranch.ColorHex("606060"),
		Warning:    ranch.ColorHex("FFAA00"),
		Danger:     ranch.ColorHex("FF0000"),
	}
}

func TestShouldReturnNilWhenTextIsEmpty(t *testing.T) {
	if got := Render(Info, "", testColors()); got != nil {
		t.Fatalf("Render(empty) = %#v, want nil", got)
	}
}

func TestShouldPaintInfoNoticeDim(t *testing.T) {
	el := Render(Info, "boom", testColors())
	spans := el.(components.MessageContent).Content.(ranch.Spans)
	if got := spans.Lines[0][0].Style.Color; got != ranch.ColorHex("606060") {
		t.Fatalf("info notice color = %v, want dim 606060", got)
	}
}

func TestShouldPaintWarnNoticeInWarningColor(t *testing.T) {
	el := Render(Warn, "boom", testColors())
	spans := el.(components.MessageContent).Content.(ranch.Spans)
	if got := spans.Lines[0][0].Style.Color; got != ranch.ColorHex("FFAA00") {
		t.Fatalf("warn notice color = %v, want warning FFAA00", got)
	}
}

func TestShouldPaintErrorNoticeInDangerColor(t *testing.T) {
	el := Render(Error, "boom", testColors())
	spans := el.(components.MessageContent).Content.(ranch.Spans)
	if got := spans.Lines[0][0].Style.Color; got != ranch.ColorHex("FF0000") {
		t.Fatalf("error notice color = %v, want danger FF0000", got)
	}
}

func TestShouldRenderTheNoticeTextInTheRow(t *testing.T) {
	el := Render(Warn, "boom", testColors())
	h := rentest.Render(t, testHost{el: el}, rentest.Size{Width: 40, Height: 2})
	defer h.Close()

	if !h.WaitText(" boom") {
		t.Fatalf("screen = %q, want the notice text behind the gutter", h.Text())
	}
}
