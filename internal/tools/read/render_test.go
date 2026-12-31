package read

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

func TestShouldDrawReadCallWithPathAndRange(t *testing.T) {
	got := spanTexts(Call(testView(), json.RawMessage(`{"path":"main.go","offset":10,"limit":5}`)))
	if got != "Read main.go:10-14" {
		t.Fatalf("Call = %q, want Read main.go:10-14", got)
	}
}

func TestShouldDrawReadCallWithoutRangeWhenWholeFile(t *testing.T) {
	got := spanTexts(Call(testView(), json.RawMessage(`{"path":"main.go"}`)))
	if got != "Read main.go" {
		t.Fatalf("Call = %q, want Read main.go", got)
	}
}

func TestShouldReturnNilForReadCallWithoutPath(t *testing.T) {
	if spans := Call(testView(), json.RawMessage(`{}`)); spans != nil {
		t.Fatalf("Call(no path) = %+v, want nil", spans)
	}
}

func TestShouldCountOneReturnedLineInReadMeta(t *testing.T) {
	got := spanTexts(Meta(testView(), nil, "only"))
	if got != " · 1 line" {
		t.Fatalf("Meta = %q, want · 1 line", got)
	}
}

func TestShouldCountReturnedLinesInReadMeta(t *testing.T) {
	got := spanTexts(Meta(testView(), nil, "a\nb\nc"))
	if got != " · 3 lines" {
		t.Fatalf("Meta = %q, want · 3 lines", got)
	}
}

func TestShouldLimitReadResultToFourLines(t *testing.T) {
	got := elementTexts(Result(testView(), nil, "a\nb\nc\nd\ne\nf"))
	want := []string{"1 a", "2 b", "3 c", "4 d", "... 2 lines"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("Result = %v, want %v", got, want)
	}
	got = elementTexts(Result(testView(), nil, "a\nb\nc\nd"))
	if len(got) != 4 {
		t.Fatalf("Result(four lines) = %v, want four lines and no hidden-lines marker", got)
	}
}

func TestShouldReportNoReadMetaWhenResultEmpty(t *testing.T) {
	if spans := Meta(testView(), nil, ""); spans != nil {
		t.Fatalf("Meta(empty) = %+v, want nil", spans)
	}
}
