package tool

import (
	"encoding/json"
	"testing"

	"github.com/bluespada/ranch"
	"github.com/bluespada/ranch-ui-kit/components"
	"github.com/bluespada/ranch/pkg/rentest"
)

func probeRegistry(name string, call func(RenderContext, json.RawMessage) []ranch.Span) *Registry {
	registry := NewRegistry()
	registry.Register(name, Renderer{Call: call})
	return registry
}

func TestShouldUseRegisteredRendererWhenToolNameMatches(t *testing.T) {
	registry := probeRegistry("probe_tool", func(RenderContext, json.RawMessage) []ranch.Span {
		return []ranch.Span{{Text: "ProbeTool(alpha)"}}
	})
	el := Render(Input{Name: "probe_tool", Renderers: registry}, testColors())
	h := rentest.Render(t, testHost{el: el}, rentest.Size{Width: 60, Height: 2})
	defer h.Close()

	if !h.WaitText("• ProbeTool(alpha) (ctrl+o to expand)") {
		t.Fatalf("screen = %q, want the registered renderer header", h.Text())
	}
}

func TestShouldFallBackToGenericHeaderWhenToolHasNoRenderer(t *testing.T) {
	el := Render(Input{Name: "unregistered_tool"}, testColors())
	h := rentest.Render(t, testHost{el: el}, rentest.Size{Width: 60, Height: 2})
	defer h.Close()

	if !h.WaitText("• UnregisteredTool (ctrl+o to expand)") {
		t.Fatalf("screen = %q, want the generic header", h.Text())
	}
}

func TestShouldFallBackToGenericHeaderWhenRegisteredRendererReturnsNothing(t *testing.T) {
	registry := probeRegistry("silent_probe", func(RenderContext, json.RawMessage) []ranch.Span {
		return nil
	})
	el := Render(Input{Name: "silent_probe", Renderers: registry}, testColors())
	h := rentest.Render(t, testHost{el: el}, rentest.Size{Width: 60, Height: 2})
	defer h.Close()

	if !h.WaitText("• SilentProbe (ctrl+o to expand)") {
		t.Fatalf("screen = %q, want the generic header when the renderer returned nothing", h.Text())
	}
}

func TestShouldMarkCanceledToolHeader(t *testing.T) {
	registry := probeRegistry("cancel_probe", func(RenderContext, json.RawMessage) []ranch.Span {
		return []ranch.Span{{Text: "CancelProbe"}}
	})
	el := Render(Input{Name: "cancel_probe", Renderers: registry, Canceled: true}, testColors())
	h := rentest.Render(t, testHost{el: el}, rentest.Size{Width: 60, Height: 2})
	defer h.Close()

	if !h.WaitText("• CancelProbe canceled (ctrl+o to expand)") {
		t.Fatalf("screen = %q, want the canceled suffix", h.Text())
	}
}

func TestShouldColorCanceledGutterWithWarning(t *testing.T) {
	colors := testColors()
	el := Render(Input{Name: "shell", Canceled: true}, colors).(components.MessageContent)
	if gutter, ok := el.Prefix.(components.Gutter); !ok || gutter.Color != colors.Warning {
		t.Fatalf("canceled prefix = %+v, want a Warning gutter", el.Prefix)
	}
}
