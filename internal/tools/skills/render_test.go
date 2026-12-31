package skills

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
	}}
}

func spanTexts(spans []ranch.Span) string {
	parts := make([]string, 0, len(spans))
	for _, span := range spans {
		parts = append(parts, span.Text)
	}
	return strings.Join(parts, "")
}

func TestShouldDrawSkillsSearchCallWithQuery(t *testing.T) {
	got := spanTexts(RenderSearchCall(testView(), json.RawMessage(`{"query":"git commit"}`)))
	if got != "SkillsSearch git commit" {
		t.Fatalf("SearchCall = %q, want SkillsSearch git commit", got)
	}
}

func TestShouldDrawSkillsReadCallWithName(t *testing.T) {
	got := spanTexts(RenderReadCall(testView(), json.RawMessage(`{"name":"git-commit"}`)))
	if got != "SkillsRead git-commit" {
		t.Fatalf("ReadCall = %q, want SkillsRead git-commit", got)
	}
}

func TestShouldDrawSkillNameAndDescriptionWhenSearchResultExpanded(t *testing.T) {
	elements := RenderSearchResult(testView(), nil, `[{"name":"git-commit","description":"commit changes","path":"/x/SKILL.md"}]`)
	if len(elements) != 1 {
		t.Fatalf("SearchResult = %d elements, want 1", len(elements))
	}
	spans, ok := elements[0].(ranch.Spans)
	if !ok || len(spans.Lines) == 0 || spanTexts(spans.Lines[0]) != "git-commit commit changes" {
		t.Fatalf("SearchResult = %+v, want the skill name and description", elements)
	}
}

func TestShouldDrawSkillBodyLinesWhenReadResultExpanded(t *testing.T) {
	elements := RenderReadResult(testView(), nil, "line one\nline two")
	if len(elements) != 2 {
		t.Fatalf("ReadResult = %d elements, want 2", len(elements))
	}
}
