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

func TestShouldReportNoReadMetaWhenResultEmpty(t *testing.T) {
	if spans := Meta(testView(), nil, ""); spans != nil {
		t.Fatalf("Meta(empty) = %+v, want nil", spans)
	}
}
