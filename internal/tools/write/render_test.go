package write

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
		Success:    ranch.ColorHex("00FF00"),
	}}
}

func spanTexts(spans []ranch.Span) string {
	parts := make([]string, 0, len(spans))
	for _, span := range spans {
		parts = append(parts, span.Text)
	}
	return strings.Join(parts, "")
}

func TestShouldDrawWriteCallWithPath(t *testing.T) {
	got := spanTexts(Call(testView(), json.RawMessage(`{"path":"out.txt","content":"x"}`)))
	if got != "Write out.txt" {
		t.Fatalf("Call = %q, want Write out.txt", got)
	}
}

func TestShouldDrawWriteMetaWithAddedLines(t *testing.T) {
	got := spanTexts(Meta(testView(), json.RawMessage(`{"path":"out.txt","content":"one\ntwo"}`), ""))
	if got != " · +2" {
		t.Fatalf("Meta = %q, want · +2", got)
	}
}

func TestShouldDrawAddedLinesWhenWriteResultExpanded(t *testing.T) {
	elements := Result(testView(), json.RawMessage(`{"path":"out.txt","content":"one\ntwo"}`), "")
	got := make([]string, 0, len(elements))
	for _, element := range elements {
		spans, ok := element.(ranch.Spans)
		if !ok || len(spans.Lines) == 0 {
			continue
		}
		got = append(got, spanTexts(spans.Lines[0]))
	}
	if strings.Join(got, "|") != "+one|+two" {
		t.Fatalf("Result = %v, want [+one +two]", got)
	}
}
