package tool

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/bluespada/ranch"
	"github.com/bluespada/ranch/pkg/rentest"

	"github.com/bluespada/ox/internal/tools"
)

func TestShouldDrawBuiltinToolThroughItsDefinitionRenderer(t *testing.T) {
	registry := NewRegistry()
	registry.Register(tools.FunctionDefinition{
		Name: "probe_tool",
		RenderCall: func(tools.View, json.RawMessage) []ranch.Span {
			return []ranch.Span{{Text: "ProbeTool(alpha)"}}
		},
	})
	el := Render(Input{Name: "probe_tool", Renderers: registry}, testColors())
	h := rentest.Render(t, testHost{el: el}, rentest.Size{Width: 60, Height: 2})
	defer h.Close()

	if !waitText(t, h, "• ProbeTool(alpha) (ctrl+o to expand)") {
		t.Fatalf("screen = %q, want the definition's renderer header", h.Text())
	}
}

func TestShouldFallBackToDisplayNameWhenToolShipsNoRenderer(t *testing.T) {
	el := Render(Input{Name: "mcp_playwright_click"}, testColors())
	h := rentest.Render(t, testHost{el: el}, rentest.Size{Width: 60, Height: 2})
	defer h.Close()

	if !waitText(t, h, "• McpPlaywrightClick (ctrl+o to expand)") {
		t.Fatalf("screen = %q, want the generic display name for a tool with no renderer", h.Text())
	}
}

func TestShouldDrawBuiltinRowMetaFromDefinitionInAGroupLine(t *testing.T) {
	el := Render(Input{Name: "shell", Expanded: true, Calls: []Call{
		{Name: "read", Args: `{"path":"a.go"}`, Text: "a\nb", DurationMs: 12},
		{Name: "write", Args: `{"path":"b.go","content":"one"}`, Text: "wrote", DurationMs: 7},
	}}, testColors())
	h := rentest.Render(t, testHost{el: el}, rentest.Size{Width: 70, Height: 10})
	defer h.Close()

	screen := h.Text()
	if !waitText(t, h, "├ Read a.go · 2 lines · 12ms") {
		t.Fatalf("screen = %q, want the read meta on its group line", screen)
	}
	if !waitText(t, h, "└ Write b.go · +1 · 7ms") {
		t.Fatalf("screen = %q, want the write meta on its group line", screen)
	}
}

func TestShouldRejectRegisterWhenDefinitionHasNoName(t *testing.T) {
	registry := NewRegistry()
	registry.Register(tools.FunctionDefinition{})
	if registry.Has("") {
		t.Fatal("Register(empty name) registered a renderer, want it ignored")
	}
}

func TestShouldKeepCodemodeResultLinesBounded(t *testing.T) {
	el := Render(Input{Name: CodemodeName, Args: `{"code":"1"}`, Text: "a\nb\nc\nd\ne", Expanded: true}, testColors())
	h := rentest.Render(t, testHost{el: el}, rentest.Size{Width: 60, Height: 10})
	defer h.Close()

	if !strings.Contains(h.Text(), "…") {
		t.Fatalf("screen = %q, want the codemode result truncated with an ellipsis", h.Text())
	}
}

func TestShouldReadNestedCallsFromTheCodemodeResultEnvelope(t *testing.T) {
	calls := recordedCalls(`{"result":{"ok":true},"calls":[{"name":"shell","arguments":{"command":"ls"},"result":"a","durationMs":30},{"name":"read","arguments":{"path":"a.go"},"error":"missing","durationMs":11}]}`)
	if len(calls) != 2 {
		t.Fatalf("recordedCalls = %+v, want two calls", calls)
	}
	if calls[0].Name != "shell" || calls[0].Args != `{"command":"ls"}` || calls[0].Text != "a" || calls[0].Failed || calls[0].DurationMs != 30 {
		t.Fatalf("first call = %+v, want the shell call with its arguments and result", calls[0])
	}
	if calls[1].Name != "read" || !calls[1].Failed || calls[1].Text != "missing" {
		t.Fatalf("second call = %+v, want the read call marked failed with its error", calls[1])
	}
}

func TestShouldRenderRecordedCallsAsATreeWhenACodemodeRowIsReplayed(t *testing.T) {
	el := Render(Input{
		Name:     CodemodeName,
		Args:     `{"code":"const r = await shell('ls'); return {out: r.stdout}"}`,
		Text:     `{"result":{"out":"a"},"calls":[{"name":"shell","arguments":{"command":"ls"},"result":"{\"stdout\":\"a\\n\",\"stderr\":\"\",\"exitCode\":0,\"running\":false}","durationMs":30},{"name":"read","arguments":{"path":"a.go"},"result":"x","durationMs":11}]}`,
		Expanded: true,
	}, testColors())
	h := rentest.Render(t, testHost{el: el}, rentest.Size{Width: 70, Height: 12})
	defer h.Close()

	if !waitText(t, h, "• Ran Shell, Read · 2 calls (ctrl+o to collapse)") {
		t.Fatalf("screen = %q, want the replayed codemode header naming both calls", h.Text())
	}
	if !waitText(t, h, "├ Shell ls · 1 line · 30ms") {
		t.Fatalf("screen = %q, want the shell call with its arguments and duration", h.Text())
	}
	if !waitText(t, h, "└ Read a.go · 1 line · 11ms") {
		t.Fatalf("screen = %q, want the read call with its arguments and duration", h.Text())
	}
}

func TestShouldRenderCodemodeResultObjectWhenTheRowHasNoCalls(t *testing.T) {
	el := Render(Input{
		Name:     CodemodeName,
		Args:     `{"code":"return {answer: 42}"}`,
		Text:     `{"result":{"answer":42}}`,
		Expanded: true,
	}, testColors())
	h := rentest.Render(t, testHost{el: el}, rentest.Size{Width: 60, Height: 10})
	defer h.Close()

	if !waitText(t, h, "answer") || !waitText(t, h, "42") {
		t.Fatalf("screen = %q, want the returned object's fields", h.Text())
	}
}
