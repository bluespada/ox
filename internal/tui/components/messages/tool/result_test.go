package tool

import (
	"encoding/json"
	"testing"

	"github.com/bluespada/ranch"
	"github.com/bluespada/ranch/pkg/rentest"

	"github.com/bluespada/ox/internal/tools"
)

func TestShouldRenderResultBodyFromRendererWhenExpanded(t *testing.T) {
	registry := NewRegistry()
	registry.RegisterRenderer("body_probe", Renderer{
		Call: func(tools.View, json.RawMessage) []ranch.Span { return nil },
		Result: func(tools.View, json.RawMessage, string) []ranch.Element {
			return []ranch.Element{ranch.Text{Child: "BodyFromRenderer"}}
		},
	})
	el := Render(Input{Name: "body_probe", Args: "{}", Text: "raw", Expanded: true, Renderers: registry}, testColors())
	h := rentest.Render(t, testHost{el: el}, rentest.Size{Width: 60, Height: 6})
	defer h.Close()

	if !h.WaitText("BodyFromRenderer") {
		t.Fatalf("screen = %q, want the renderer's result body", h.Text())
	}
	if h.WaitText("raw") {
		t.Fatalf("screen = %q, want the raw result replaced by the renderer body", h.Text())
	}
}

func TestShouldFallBackToRawDetailsWhenResultRendererIsNil(t *testing.T) {
	registry := NewRegistry()
	registry.RegisterRenderer("body_probe", Renderer{
		Call: func(tools.View, json.RawMessage) []ranch.Span { return nil },
	})
	el := Render(Input{Name: "body_probe", Args: "{}", Text: "raw", Expanded: true, Renderers: registry}, testColors())
	h := rentest.Render(t, testHost{el: el}, rentest.Size{Width: 60, Height: 6})
	defer h.Close()

	if !h.WaitText("raw") {
		t.Fatalf("screen = %q, want the raw result text when no result renderer exists", h.Text())
	}
}

func TestShouldNotRenderResultBodyWhenCollapsed(t *testing.T) {
	registry := NewRegistry()
	registry.RegisterRenderer("body_probe", Renderer{
		Call: func(tools.View, json.RawMessage) []ranch.Span { return nil },
		Result: func(tools.View, json.RawMessage, string) []ranch.Element {
			return []ranch.Element{ranch.Text{Child: "BodyFromRenderer"}}
		},
	})
	el := Render(Input{Name: "body_probe", Args: "{}", Text: "raw", Renderers: registry}, testColors())
	h := rentest.Render(t, testHost{el: el}, rentest.Size{Width: 60, Height: 2})
	defer h.Close()

	if h.WaitText("BodyFromRenderer") {
		t.Fatalf("screen = %q, want the result body hidden while collapsed", h.Text())
	}
}
