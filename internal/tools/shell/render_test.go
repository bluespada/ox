package shell

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"

	"github.com/bluespada/ox/internal/tools"
)

func testView() tools.View {
	return tools.View{Colors: &uikit.Colors{
		Foreground: ranch.ColorHex("FFFFFF"),
		Muted:      ranch.ColorHex("808080"),
		Dim:        ranch.ColorHex("404040"),
		Danger:     ranch.ColorHex("FF0000"),
		Warning:    ranch.ColorHex("FFA500"),
	}}
}

func spanTexts(spans []ranch.Span) string {
	parts := make([]string, 0, len(spans))
	for _, span := range spans {
		parts = append(parts, span.Text)
	}
	return strings.Join(parts, "")
}

func elementTexts(elements []ranch.Element) []string {
	out := make([]string, 0, len(elements))
	for _, element := range elements {
		spans, ok := element.(ranch.Spans)
		if !ok || len(spans.Lines) == 0 {
			continue
		}
		out = append(out, spanTexts(spans.Lines[0]))
	}
	return out
}

func TestShouldDrawShellCallWithCommandFlattened(t *testing.T) {
	got := spanTexts(RenderCall(testView(), json.RawMessage(`{"command":"echo a\necho b"}`)))
	if got != "Shell echo a echo b" {
		t.Fatalf("Call = %q, want the command on one line", got)
	}
}

func TestShouldDrawShellOutputAndKillCallsWithID(t *testing.T) {
	if got := spanTexts(RenderOutputCall(testView(), json.RawMessage(`{"id":"3"}`))); got != "ShellOutput 3" {
		t.Fatalf("OutputCall = %q, want ShellOutput 3", got)
	}
	if got := spanTexts(RenderKillCall(testView(), json.RawMessage(`{"id":"3"}`))); got != "ShellKill 3" {
		t.Fatalf("KillCall = %q, want ShellKill 3", got)
	}
}

func TestShouldDrawStdoutStderrAndExitCodeWhenShellResultHasThem(t *testing.T) {
	elements := RenderResult(testView(), nil, `{"stdout":"out","stderr":"err","exitCode":1,"running":false}`)
	got := elementTexts(elements)
	want := []string{"out", "err", "exit 1"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("RenderResult = %v, want %v", got, want)
	}
}

func TestShouldDrawRunningAndTimedOutLabelsWhenShellResultSaysSo(t *testing.T) {
	running := elementTexts(RenderResult(testView(), nil, `{"stdout":"","stderr":"","running":true}`))
	if len(running) != 1 || running[0] != "running" {
		t.Fatalf("RenderResult(running) = %v, want the running label", running)
	}
	timedOut := elementTexts(RenderResult(testView(), nil, `{"stdout":"","stderr":"","timedOut":true}`))
	if len(timedOut) != 1 || timedOut[0] != "timed out" {
		t.Fatalf("RenderResult(timedOut) = %v, want the timed out label", timedOut)
	}
}

func TestShouldLimitShellResultToFourLines(t *testing.T) {
	elements := RenderResult(testView(), nil, `{"stdout":"a\nb\nc\nd\ne\nf","stderr":"","exitCode":0,"running":false}`)
	got := elementTexts(elements)
	want := []string{"a", "b", "c", "d", "... 2 lines"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("RenderResult = %v, want %v", got, want)
	}
}

func TestShouldCountHiddenLinesAcrossStdoutAndStderr(t *testing.T) {
	elements := RenderResult(testView(), nil, `{"stdout":"a\nb\nc","stderr":"x\ny\nz","exitCode":1,"running":false}`)
	got := elementTexts(elements)
	want := []string{"a", "b", "c", "x", "... 2 lines", "exit 1"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("RenderResult = %v, want %v", got, want)
	}
}

func TestShouldDrawShellMetaWithOutputLinesAndTimeout(t *testing.T) {
	got := spanTexts(RenderMeta(testView(), json.RawMessage(`{"command":"ls","timeout":10}`), `{"stdout":"a\nb","stderr":"err"}`))
	if got != " · 3 lines · timeout=10s" {
		t.Fatalf("RenderMeta = %q, want · 3 lines · timeout=10s", got)
	}
}

func TestShouldDrawShellMetaWithOneLineSingular(t *testing.T) {
	got := spanTexts(RenderMeta(testView(), json.RawMessage(`{"command":"ls"}`), `{"stdout":"a"}`))
	if got != " · 1 line" {
		t.Fatalf("RenderMeta = %q, want · 1 line", got)
	}
}
