package skills

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/bluespada/ranch"

	"github.com/bluespada/ox/internal/tools"
)

// RenderSearchCall draws "SkillsSearch(query)".
func RenderSearchCall(view tools.View, args json.RawMessage) []ranch.Span {
	var parsed searchArguments
	if err := json.Unmarshal(args, &parsed); err != nil || parsed.Query == "" {
		return nil
	}
	return title(view, "SkillsSearch", oneLine(parsed.Query))
}

// maxResultLines bounds the lines a result renderer draws.
const maxResultLines = 4

// RenderSearchResult draws up to maxResultLines matches as a bold name and
// muted description. Matches past the limit collapse to one
// "... N skills" line.
func RenderSearchResult(view tools.View, _ json.RawMessage, text string) []ranch.Element {
	var matches []SearchResult
	if err := json.Unmarshal([]byte(text), &matches); err != nil || len(matches) == 0 {
		return nil
	}
	shown := matches[:min(len(matches), maxResultLines)]
	out := make([]ranch.Element, 0, len(shown)+1)
	for _, match := range shown {
		spans := []ranch.Span{{Text: match.Name, Style: ranch.TextStyle{Color: view.Colors.Foreground, Bold: true}}}
		if match.Description != "" {
			spans = append(spans, ranch.Span{Text: " " + match.Description, Style: ranch.TextStyle{Color: view.Colors.Muted}})
		}
		out = append(out, ranch.Spans{Lines: [][]ranch.Span{spans}, Wrap: true})
	}
	if len(matches) > maxResultLines {
		label := strconv.Itoa(len(matches)-maxResultLines) + " skills"
		if len(matches)-maxResultLines == 1 {
			label = "1 skill"
		}
		out = append(out, ranch.Spans{Lines: [][]ranch.Span{{{Text: "... " + label, Style: ranch.TextStyle{Color: view.Colors.Dim}}}}, Wrap: true})
	}
	return out
}

// RenderReadCall draws "SkillsRead(name)".
func RenderReadCall(view tools.View, args json.RawMessage) []ranch.Span {
	var parsed readArguments
	if err := json.Unmarshal(args, &parsed); err != nil || parsed.Name == "" {
		return nil
	}
	return title(view, "SkillsRead", parsed.Name)
}

// RenderReadResult draws up to maxResultLines lines of the skill's markdown
// body as muted lines. Lines past the limit collapse to one
// "... N lines" line.
func RenderReadResult(view tools.View, _ json.RawMessage, text string) []ranch.Element {
	if text == "" {
		return nil
	}
	lines := splitLines(text)
	shown := lines[:min(len(lines), maxResultLines)]
	out := make([]ranch.Element, 0, len(shown)+1)
	for _, line := range shown {
		out = append(out, ranch.Spans{Lines: [][]ranch.Span{{{Text: expandTabs(line), Style: ranch.TextStyle{Color: view.Colors.Muted}}}}, Wrap: true})
	}
	if len(lines) > maxResultLines {
		label := strconv.Itoa(len(lines)-maxResultLines) + " lines"
		if len(lines)-maxResultLines == 1 {
			label = "1 line"
		}
		out = append(out, ranch.Spans{Lines: [][]ranch.Span{{{Text: "... " + label, Style: ranch.TextStyle{Color: view.Colors.Dim}}}}, Wrap: true})
	}
	return out
}

func title(view tools.View, name, arg string) []ranch.Span {
	spans := []ranch.Span{{Text: name, Style: ranch.TextStyle{Color: view.Colors.Foreground, Bold: true}}}
	if arg != "" {
		spans = append(spans, ranch.Span{Text: " " + arg, Style: ranch.TextStyle{Color: view.Colors.Muted}})
	}
	return spans
}

func splitLines(text string) []string {
	text = strings.TrimRight(text, "\n")
	if text == "" {
		return nil
	}
	return strings.Split(text, "\n")
}

func oneLine(text string) string {
	return strings.Join(strings.Fields(text), " ")
}

func expandTabs(text string) string {
	return strings.ReplaceAll(text, "\t", "   ")
}
