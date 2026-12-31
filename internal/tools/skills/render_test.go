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

func TestShouldLimitSkillsSearchResultToFourSkills(t *testing.T) {
	text := `[{"name":"a","description":"da"},{"name":"b","description":"db"},{"name":"c","description":"dc"},{"name":"d","description":"dd"},{"name":"e","description":"de"},{"name":"f","description":"df"}]`
	got := elementTexts(RenderSearchResult(testView(), nil, text))
	want := []string{"a da", "b db", "c dc", "d dd", "... 2 skills"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("SearchResult = %v, want %v", got, want)
	}
	text = `[{"name":"a"},{"name":"b"},{"name":"c"},{"name":"d"},{"name":"e"}]`
	got = elementTexts(RenderSearchResult(testView(), nil, text))
	if len(got) != 5 || got[4] != "... 1 skill" {
		t.Fatalf("SearchResult(five) = %v, want four matches and ... 1 skill", got)
	}
}

func TestShouldDrawSkillBodyLinesWhenReadResultExpanded(t *testing.T) {
	elements := RenderReadResult(testView(), nil, "line one\nline two")
	if len(elements) != 2 {
		t.Fatalf("ReadResult = %d elements, want 2", len(elements))
	}
}

func TestShouldLimitSkillBodyToFourLines(t *testing.T) {
	got := elementTexts(RenderReadResult(testView(), nil, "a\nb\nc\nd\ne\nf"))
	want := []string{"a", "b", "c", "d", "... 2 lines"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("ReadResult = %v, want %v", got, want)
	}
	got = elementTexts(RenderReadResult(testView(), nil, "a\nb\nc\nd\ne"))
	if len(got) != 5 || got[4] != "... 1 line" {
		t.Fatalf("ReadResult(five) = %v, want four lines and ... 1 line", got)
	}
}
