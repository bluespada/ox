package edit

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
		Success:    ranch.ColorHex("00FF00"),
		Danger:     ranch.ColorHex("FF0000"),
	}}
}

func spanTexts(spans []ranch.Span) string {
	parts := make([]string, 0, len(spans))
	for _, span := range spans {
		parts = append(parts, span.Text)
	}
	return strings.Join(parts, "")
}

func TestShouldDrawEditCallWithPath(t *testing.T) {
	got := spanTexts(Call(testView(), json.RawMessage(`{"path":"note.txt","oldText":"a","newText":"b"}`)))
	if got != "Edit note.txt" {
		t.Fatalf("Call = %q, want Edit note.txt", got)
	}
}

func TestShouldDrawEditMetaWithAddedAndRemovedLines(t *testing.T) {
	got := spanTexts(Meta(testView(), json.RawMessage(`{"path":"a","oldText":"old","newText":"new\nnew2"}`), ""))
	if got != " · +2 -1" {
		t.Fatalf("Meta = %q, want · +2 -1", got)
	}
}

func TestShouldDrawEditPatchCallWithPath(t *testing.T) {
	got := spanTexts(PatchCall(testView(), json.RawMessage(`{"path":"note.txt","patch":"@@ -1 +1 @@"}`)))
	if got != "EditPatch note.txt" {
		t.Fatalf("PatchCall = %q, want EditPatch note.txt", got)
	}
}

func TestShouldDrawPatchMetaIgnoringFileHeaders(t *testing.T) {
	patch := "--- a\n+++ b\n@@ -1 +1 @@\n-old\n+new\n+more"
	got := spanTexts(PatchMeta(testView(), json.RawMessage(`{"path":"a","patch":"--- a\n+++ b\n@@ -1 +1 @@\n-old\n+new\n+more"}`), ""))
	if got != " · +2 -1" {
		t.Fatalf("PatchMeta = %q, want · +2 -1 for %q", got, patch)
	}
}

func TestShouldDrawRemovedBeforeAddedLinesWhenEditResultExpanded(t *testing.T) {
	elements := Result(testView(), json.RawMessage(`{"path":"a","oldText":"old","newText":"new"}`), "")
	got := make([]string, 0, len(elements))
	for _, element := range elements {
		spans, ok := element.(ranch.Spans)
		if !ok || len(spans.Lines) == 0 {
			continue
		}
		got = append(got, spanTexts(spans.Lines[0]))
	}
	if len(got) != 2 || got[0] != "-old" || got[1] != "+new" {
		t.Fatalf("Result = %v, want [-old +new]", got)
	}
}
